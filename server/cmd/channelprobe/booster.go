package main

import (
	"context"
	"crypto/rand"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"fmt"
	"math/big"
	"time"
)

// rollBooster 按当前 PVF 的 [booster info] 权重表抽一条奖励。权重为 0 的条目不参与;
// 全部权重为 0 时返回错误(宁可拒绝开箱,也不随手挑一条当奖励)。
func rollBooster(entries []catalog.BoosterEntry) (catalog.BoosterEntry, error) {
	var total int64
	for _, e := range entries {
		total += int64(e.Weight)
	}
	if total <= 0 {
		return catalog.BoosterEntry{}, fmt.Errorf("booster table has no positive weight")
	}
	n, e := rand.Int(rand.Reader, big.NewInt(total))
	if e != nil {
		return catalog.BoosterEntry{}, e
	}
	pick := n.Int64()
	for _, entry := range entries {
		if pick < int64(entry.Weight) {
			return entry, nil
		}
		pick -= int64(entry.Weight)
	}
	return entries[len(entries)-1], nil
}

// openBooster 执行一次开箱:按权重抽一条奖励,再在一个事务里扣箱子、按
// [need material] 扣材料、把奖励落进它该在的那一页。返回值里的 granted 就是
// 真正落进背包的那几条,应答行数直接用它——应答与事务必须说的是同一件事。
//
// 现在只有 CMD160 ENUM_CMDPACKET_USE_BOOSTER_ITEM(开箱道具的专用命令,请求只给格号)
// 走这里;CMD44 那条以后若也接开箱,共用同一套抽取与落位规则。
//
// 奖励只要有一条无法解析(未取证的种类/页码)或材料不足,整次拒绝,箱子不动。
func openBooster(
	store *characters.Store,
	role int64,
	slot uint16,
	template uint32,
	row catalog.ShopItem,
	resolve func(uint32) (catalog.Item, bool),
) (characters.Item, []characters.BoosterGranted, error) {
	return openBoosterBatch(store, role, slot, template, row, resolve, 1)
}
func openBoosterBatch(store *characters.Store, role int64, slot uint16, template uint32, row catalog.ShopItem, resolve func(uint32) (catalog.Item, bool), count uint32, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	var box characters.Item
	if !boosterBatchAllowed567(template, count, permits) {
		return box, nil, fmt.Errorf("box batch outside bounded request limit")
	}
	if !permanentItems && row.Expires != "" {
		expiry, e := time.ParseInLocation("2006-01-02 15:04:05", row.Expires, time.FixedZone("China", 8*3600))
		if e != nil || !time.Now().Before(expiry) {
			return box, nil, fmt.Errorf("box expired or invalid expiration")
		}
	}
	if len(row.Booster) == 0 {
		return box, nil, fmt.Errorf("item %d has no sourced booster table", template)
	}
	var rewards []characters.BoosterReward
	for _, batchPart := range boosterBatchChunks567(count, permits) {
		for n := uint32(0); n < batchPart; n++ {
			picked, e := rollBooster(row.Booster)
			if e != nil {
				return box, nil, e
			}
			rewardDef, known := resolve(picked.Template)
			rw := characters.BoosterReward{Template: picked.Template, Count: picked.Count, Durability: rewardDef.Durability}
			switch {
			case picked.Template == 2:
				return box, nil, fmt.Errorf("booster reward template 2 is not an item in the current PVF")
			case !known:
				return box, nil, fmt.Errorf("booster reward %d is absent from the catalog", picked.Template)
			case rewardDef.Stackable:
				rw.Stackable = true
				rw.StackLimit = rewardDef.StackLimit
				min, max, ok := characters.StackableSlotRange(rewardDef.Kind)
				if !ok {
					return box, nil, fmt.Errorf("booster reward %d kind %q has no sourced bag page", picked.Template, rewardDef.Kind)
				}
				rw.SlotMin, rw.SlotMax = min, max
			}
			rewards = append(rewards, rw)
		}
	}
	materialCount := uint64(row.NeedMaterialCount) * uint64(count)
	if materialCount > uint64(^uint32(0)) {
		return box, nil, fmt.Errorf("batch material overflow")
	}
	origin := fmt.Sprintf("booster:%d:%d:%d", role, template, time.Now().UnixNano())
	box, granted, e := store.UseBooster(context.Background(), characters.BoosterUse{Batch: boosterBatchPermit567(permits),
		Count: count,
		Role:  role, Origin: origin, Slot: slot, Template: template,
		Material: row.NeedMaterial, MaterialCount: uint32(materialCount),
		Rewards: rewards,
	})
	if e != nil {
		return box, nil, e
	}
	return box, granted, nil
}

func openOrderOmenCoupon(l *catalog.OrderLoot, store *characters.Store, role int64, slot uint16, template, count uint32, resolve func(uint32) (catalog.Item, bool), permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	if !boosterBatchAllowed567(template, count, permits) {
		return characters.Item{}, nil, fmt.Errorf("invalid omen coupon count")
	}
	var rewards []characters.BoosterReward
	for _, batchPart := range boosterBatchChunks567(count, permits) {
		for i := uint32(0); i < batchPart; i++ {
			roll, err := l.RollOmenCoupon(template, nil)
			if err != nil {
				return characters.Item{}, nil, err
			}
			for _, r := range roll {
				def, ok := resolve(r.Item)
				if !ok {
					return characters.Item{}, nil, fmt.Errorf("missing omen coupon reward %d", r.Item)
				}
				reward := characters.BoosterReward{Template: r.Item, Count: r.Count, Stackable: def.Stackable, StackLimit: def.StackLimit, Durability: def.Durability}
				if def.Stackable {
					lo, hi, ok := characters.StackableSlotRange(def.Kind)
					if !ok {
						return characters.Item{}, nil, fmt.Errorf("invalid omen reward page")
					}
					reward.SlotMin, reward.SlotMax = lo, hi
				}
				rewards = append(rewards, reward)
			}
		}
	}
	return store.UseBooster(context.Background(), characters.BoosterUse{Batch: boosterBatchPermit567(permits), Count: count, Role: role, Slot: slot, Template: template, Origin: fmt.Sprintf("order-omen:%d:%d", role, time.Now().UnixNano()), Rewards: rewards})
}
