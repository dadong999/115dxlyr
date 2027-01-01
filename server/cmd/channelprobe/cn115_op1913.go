package main

import (
	"context"
	"encoding/binary"
	"time"
)

func init() { registerCn115Proto(1913, dnlNpcGift) }

// dnlNpcGift mirrors Cn115DnlNpcGiftHandler (C1913):u32 npcKey + u32 itemId。
// 扣家园材料袋 1 个该材料、好感 +10(上限 200)、今日次数 +1,回 S1913(12B)后再推
// CN2074/2075 与 CN2086;无材料或次数用尽只刷新列表与材料袋,不回包。
func dnlNpcGift(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 21 || len(env.plain) < 8 {
		return nil
	}
	npcID := binary.LittleEndian.Uint32(env.plain[0:4])
	itemID := binary.LittleEndian.Uint32(env.plain[4:8])
	if npcID == 0 || itemID == 0 {
		return nil
	}
	ctx := context.Background()
	bag, err := env.store.DnlMaterialBag(ctx)
	if err != nil {
		return nil
	}
	if bag[itemID] < 1 {
		env.log("dnl_gift_no_item", map[string]any{"npc": npcID, "item": itemID})
		if err = dnlSendNpcList(env); err != nil {
			return err
		}
		return dnlSendMaterialBag(env)
	}
	day := dnlDay(time.Now())
	count, err := env.store.DnlTodayGiftCount(ctx, env.role.ID, npcID, day)
	if err != nil {
		return nil
	}
	if dnlDailyGiftLimit-count <= 0 {
		env.log("dnl_gift_limit_reached", map[string]any{"npc": npcID})
		if err = dnlSendNpcList(env); err != nil {
			return err
		}
		return dnlSendMaterialBag(env)
	}
	if _, err = env.store.DnlMaterialBagRemove(ctx, itemID, 1); err != nil {
		return nil
	}
	favor, err := env.store.DnlAddNpcFavor(ctx, env.role.ID, npcID, 10)
	if err != nil {
		return nil
	}
	if _, err = env.store.DnlAddTodayGiftCount(ctx, env.role.ID, npcID, day); err != nil {
		return nil
	}
	if favor > 200 {
		favor = 200
	}
	ack := make([]byte, 12)
	ack[0] = 1
	binary.LittleEndian.PutUint32(ack[1:5], npcID)
	binary.LittleEndian.PutUint32(ack[5:9], itemID)
	ack[9] = 0
	binary.LittleEndian.PutUint16(ack[10:12], uint16(favor))
	env.log("dnl_gift_ok", map[string]any{"npc": npcID, "item": itemID, "favor": favor})
	if err = env.send(1, 1913, ack); err != nil {
		return err
	}
	if err = dnlSendNpcList(env); err != nil {
		return err
	}
	return dnlSendMaterialBag(env)
}
