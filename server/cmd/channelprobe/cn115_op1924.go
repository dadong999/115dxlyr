package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand"
	"time"

	"dnflocal/internal/catalog"
)

func init() { registerCn115Proto(1924, dnlCraft) }

// dnlCraft mirrors Cn115DnlCraftHandler (C1924): u32 recipeNo + u32 count。
//
// 材料先扣家园材料袋、不足再扣普通背包;成品按配方 [category] 分流:
//
//	category=1(家园材料)→材料袋 2086;其余 → 普通背包对应页签。
//
// 10% 幸运时额外多发首项产出 1 倍,并在 ACK 的 bonusCount 里回报。
func dnlCraft(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 21 || len(env.plain) < 8 {
		return nil
	}
	recipeNo := binary.LittleEndian.Uint32(env.plain[0:4])
	count := binary.LittleEndian.Uint32(env.plain[4:8])
	if count < 1 || count > 100 {
		count = 1
	}
	ctx := context.Background()
	recipe, ok := catalog.DnlRecipeByNo(recipeNo)
	if !ok {
		env.log("dnl_craft_unknown_recipe", map[string]any{"recipe": recipeNo, "count": count})
		return dnlCraftAck(env, 0, recipeNo, 0)
	}
	bag, err := env.store.DnlMaterialBag(ctx)
	if err != nil {
		return dnlCraftAck(env, 0, recipeNo, 0)
	}
	items, err := env.store.Items(ctx, env.role.ID)
	if err != nil {
		return dnlCraftAck(env, 0, recipeNo, 0)
	}

	// 1) 校验材料:家园材料袋 + 普通背包合并。
	for _, mat := range recipe.Materials {
		need := uint64(mat.Count) * uint64(count)
		haveBag := uint64(bag[mat.Item])
		haveOrd := uint64(0)
		for _, it := range items {
			if it.Space == 0 && it.Template == mat.Item && it.Quantity > 0 {
				haveOrd += uint64(it.Quantity)
			}
		}
		if haveBag+haveOrd < need {
			env.log("dnl_craft_lack_material", map[string]any{
				"recipe": recipeNo, "count": count, "material": mat.Item,
				"need": need, "bag": haveBag, "ordinary": haveOrd,
			})
			if err = dnlCraftAck(env, 0, recipeNo, 0); err != nil {
				return err
			}
			return dnlSendMaterialBag(env)
		}
	}

	// 2) 幸运与产出汇总:幸运时额外多发首项 1 倍基础数量。
	lucky := rand.Intn(100) < dnlLuckyChancePercent
	var bonusCount uint32
	if lucky && len(recipe.Results) > 0 {
		bonusCount = recipe.Results[0].Count * count
	}
	homeResults := map[uint32]uint32{}
	ordResults := map[uint32]uint32{}
	toHomeBag := recipe.Category == 1
	for i, res := range recipe.Results {
		total := res.Count * count
		if i == 0 {
			total += bonusCount
		}
		if toHomeBag {
			homeResults[res.Item] += total
		} else {
			ordResults[res.Item] += total
		}
	}

	// 预检普通背包可落位(物品定义缺失/不可堆叠直接失败,不扣材料)。
	if len(ordResults) > 0 {
		if env.itemInfo == nil {
			env.log("dnl_craft_no_inv_service", map[string]any{"recipe": recipeNo})
			return dnlCraftAck(env, 0, recipeNo, 0)
		}
		for item := range ordResults {
			kind, stackable, _, ok := env.itemInfo(item)
			if !ok || !stackable || kind == "" {
				env.log("dnl_craft_bag_reject", map[string]any{"recipe": recipeNo, "item": item})
				if err = dnlCraftAck(env, 0, recipeNo, 0); err != nil {
					return err
				}
				return dnlSendMaterialBag(env)
			}
		}
	}

	// 3) 扣材料:先扣家园材料袋,不足部分扣普通背包(失败回滚已扣材料袋)。
	type rollback struct {
		item  uint32
		count uint32
	}
	var bagRollback []rollback
	deductOk := true
	for _, mat := range recipe.Materials {
		need := mat.Count * count
		if need == 0 {
			continue
		}
		removed, _ := env.store.DnlMaterialBagRemove(ctx, mat.Item, need)
		if removed > 0 {
			bagRollback = append(bagRollback, rollback{mat.Item, removed})
		}
		left := need - removed
		if left > 0 {
			for _, it := range items {
				if left == 0 {
					break
				}
				if it.Space != 0 || it.Template != mat.Item || it.Quantity == 0 {
					continue
				}
				use := it.Quantity
				if use > left {
					use = left
				}
				if _, err = env.store.ConsumeStackableCount(ctx, env.role.ID, it.Slot, it.Template, use); err != nil {
					deductOk = false
					break
				}
				left -= use
			}
			if left > 0 {
				deductOk = false
			}
		}
		if !deductOk {
			break
		}
	}
	if !deductOk {
		for _, rb := range bagRollback {
			_, _ = env.store.DnlMaterialBagAdd(ctx, rb.item, rb.count)
		}
		env.log("dnl_craft_deduct_failed", map[string]any{"recipe": recipeNo, "count": count})
		if err = dnlCraftAck(env, 0, recipeNo, 0); err != nil {
			return err
		}
		if err = dnlSendMaterialBag(env); err != nil {
			return err
		}
		return dnlSendBags(env)
	}

	// 4) 发成品:家园材料进材料袋,其余进普通背包。
	for item, total := range homeResults {
		if _, err = env.store.DnlMaterialBagAdd(ctx, item, total); err != nil {
			return err
		}
	}
	for item, total := range ordResults {
		origin := fmt.Sprintf("dnl-craft:%d:%d:%d:%d", env.role.ID, recipeNo, item, time.Now().UnixNano())
		if !dnlGrantBagReward(env, origin, item, total) {
			env.log("dnl_craft_ordinary_apply_failed", map[string]any{"recipe": recipeNo, "item": item, "total": total})
		}
	}

	// 5) 刷新材料袋 + 普通背包,回成功弹窗并解锁。
	if err = dnlSendMaterialBag(env); err != nil {
		return err
	}
	if err = dnlSendBags(env); err != nil {
		return err
	}
	env.log("dnl_craft_ok", map[string]any{
		"recipe": recipeNo, "category": recipe.Category, "count": count,
		"lucky": lucky, "bonus": bonusCount, "home": homeResults, "ordinary": ordResults,
	})
	return dnlCraftAck(env, 1, recipeNo, bonusCount)
}
