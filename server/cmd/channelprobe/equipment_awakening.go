package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// equipmentAwakeningCN handles C2259 装备调适/升品 (EquipmentAwakeningCn115).
// It mirrors C# Cn115EquipmentAwakening.Awaken: validate the worn/bag item's
// 212-byte state, price the step from the PVF awakening rule, charge gold /
// account-shared souls / bag materials atomically, rewrite the state, then
// refresh the bag and push the worn slot + 8-byte reply.
func equipmentAwakeningCN(env compatOpEnv) error {
	fail := func(reason string, notice string) error {
		env.log("equipment_awakening_rejected", map[string]any{"reason": reason})
		if notice != "" && env.role != nil {
			if msg, err := gamewire.SystemNotice(uint16(env.role.ID), notice); err == nil {
				_ = env.send(0, 12, msg)
			}
		}
		return env.send(1, 2259, gamewire.AwakeningFailure())
	}
	if env.role == nil || env.store == nil {
		return env.send(1, 2259, gamewire.AwakeningFailure())
	}
	if env.inTown != nil && !env.inTown() {
		return fail("not_in_town", "请在城镇中进行装备调适/升品。")
	}
	if env.awakening == nil || env.gear == nil {
		return fail("catalog_unavailable", "调适/升品规则未加载。")
	}
	req, err := gamewire.ParseAwakeningRequest(env.plain)
	if err != nil {
		return fail(err.Error(), "调适/升品请求无效。")
	}
	if req.Action != 0 && req.Action != 1 {
		return fail(fmt.Sprintf("unsupported action %d", req.Action), "调适/升品未完成，请确认装备和材料后重试。")
	}
	if req.Space != 0 && req.Space != 3 || req.Space == 0 && req.Slot < 9 {
		return fail("invalid address", "调适/升品未完成，请确认装备和材料后重试。")
	}
	ctx := context.Background()
	items, err := env.store.Items(ctx, env.role.ID)
	if err != nil {
		return fail("load items: "+err.Error(), "调适/升品未完成，请确认装备和材料后重试。")
	}
	var target *characters.Item
	for i := range items {
		if items[i].ID != 0 && items[i].Space == req.Space && items[i].Slot == uint16(req.Slot) {
			it := items[i]
			target = &it
			break
		}
	}
	if target == nil {
		return fail("missing item", "请选择已穿戴或背包中的装备。")
	}
	def, ok := env.gear.Item(target.Template)
	if !ok || def.Stackable {
		return fail("not equipment", "只有115级装备可以进行调适/升品。")
	}
	state := target.State
	if len(state) == 0 {
		state = make([]byte, 212)
		binary.LittleEndian.PutUint16(state[0:2], target.Slot)
		binary.LittleEndian.PutUint32(state[2:6], target.Template)
		binary.LittleEndian.PutUint16(state[11:13], target.Durability)
	}
	if len(state) != 212 || binary.LittleEndian.Uint32(state[2:6]) != target.Template || state[13] != 0 || state[109] != 0 {
		return fail("invalid state", "该装备当前无法调适/升品。")
	}
	level := int(state[197])
	key := fmt.Sprintf("awakening:%d:%d", env.role.ID, env.seq)
	now := time.Now()
	if req.Action == 1 {
		if req.Group != -1 || req.ResultItem != 0xffffffff {
			return fail("invalid reset preview", "调适初始化请求无效。")
		}
		if level == 0 {
			return fail("no awakening level", "该装备没有可初始化的调适等级。")
		}
		refund, ok := env.awakening.RefundFor(target.Template, level)
		if !ok {
			return fail("missing refund rule", "该装备没有调适返还规则。")
		}
		replayed, response, err := env.store.ResetAwakeningOnce(ctx, env.role.ID, key, env.plain, req.Space, req.Slot, target.Template, refund, gamewire.AwakeningSuccess(), now)
		if err != nil {
			return fail(err.Error(), "调适初始化未完成，请稍后重试。")
		}
		if replayed {
			env.log("equipment_awakening_replayed", nil)
		}
		if err := pushAwakeningRefresh(env, req.Space, target.Slot); err != nil {
			return err
		}
		env.log("equipment_awakening_reset", map[string]any{"role": env.role.ID, "template": target.Template, "level": level, "refunds": len(refund)})
		return env.send(1, 2259, response)
	}
	quote, ok := env.awakening.Quote(target.Template, level, req.Group)
	if !ok {
		return fail(fmt.Sprintf("no awakening rule item=%d level=%d group=%d", target.Template, level, req.Group), "该装备或材料组没有调适/升品规则。")
	}
	maxed := level == quote.Maximum
	resultItem := target.Template
	newLevel := byte(level + 1)
	upgrade := false
	if maxed {
		found := false
		for _, u := range quote.Upgrades {
			if u == req.ResultItem {
				found = true
				break
			}
		}
		if !found {
			return fail("result item not in upgrade choices", "升品目标不符合PVF规则。")
		}
		if rd, ok := env.gear.Item(req.ResultItem); !ok || rd.Stackable {
			return fail("unknown result equipment", "升品目标装备不存在。")
		}
		resultItem = req.ResultItem
		newLevel = 0
		upgrade = true
	} else if req.ResultItem != target.Template {
		return fail("result item must match current item before max level", "调适目标不符合PVF规则。")
	}
	if quote.Rate != 100 {
		return fail(fmt.Sprintf("unsupported awakening rate %d", quote.Rate), "该调适结果规则暂不支持。")
	}
	newState, err := gamewire.ApplyAwakening(state, newLevel, resultItem, upgrade)
	if err != nil {
		return fail(err.Error(), "调适/升品未完成，请确认装备和材料后重试。")
	}
	var gold uint32
	shared := map[uint32]uint32{}
	bag := map[uint32]uint32{}
	for _, m := range quote.Materials {
		if m.Count == 0 {
			continue
		}
		switch {
		case m.Item == 0:
			gold += m.Count
		case characters.SharedMaterialTemplateCN(m.Item):
			shared[m.Item] += m.Count
		default:
			bag[m.Item] += m.Count
		}
	}
	replayed, response, err := env.store.AwakenEquipmentOnce(ctx, env.role.ID, key, env.plain, req.Space, req.Slot, target.Template, newState, resultItem, gold, shared, bag, gamewire.AwakeningSuccess(), now)
	if err != nil {
		notice := "调适/升品未完成，请确认装备和材料后重试。"
		if err.Error() == "insufficient awakening gold" {
			notice = "金币不足，无法完成调适/升品。"
		} else if err.Error() == "insufficient shared awakening materials" || err.Error() == "insufficient bag awakening materials" {
			notice = "调适/升品所需材料不足，请补充材料后重试。"
		}
		return fail(err.Error(), notice)
	}
	if replayed {
		env.log("equipment_awakening_replayed", nil)
	}
	if err := pushAwakeningRefresh(env, req.Space, target.Slot); err != nil {
		return err
	}
	env.log("equipment_awakening_applied", map[string]any{"role": env.role.ID, "space": req.Space, "slot": req.Slot, "from": target.Template, "to": resultItem, "level": newLevel, "upgrade": upgrade, "gold": gold})
	return env.send(1, 2259, response)
}

func pushAwakeningRefresh(env compatOpEnv, space byte, slot uint16) error {
	items, err := env.store.Items(context.Background(), env.role.ID)
	if err != nil {
		return nil
	}
	gold, _ := env.store.Gold(context.Background(), env.role.ID)
	if err := env.send(0, 13, gamewire.MainInventorySnapshot(items, gold)); err != nil {
		return err
	}
	if inv, invErr := env.store.AccountInventoryCN(context.Background(), env.role.ID); invErr == nil {
		if err := env.send(0, 13, gamewire.AccountInventoryListCN(inv)); err != nil {
			return err
		}
	}
	if space == 3 {
		worn := spaceRowsFor(items, 3)
		if len(worn) > 0 {
			if err := env.send(0, 14, gamewire.SpaceItemUpdate(3, worn)); err != nil {
				return err
			}
		}
	}
	return nil
}
