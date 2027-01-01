package main

import (
	"encoding/binary"
)

func init() { registerCn115Proto(1910, dnlMoveItem) }

// dnlMoveItem mirrors Cn115DnlMoveItemHandler (C1910):
// u8 mode + u32 arg1 + u32 count + u8 lastByte。
//
//	mode=1 普通背包 -> 材料仓库:arg1=背包槽位号(只允许 10332000..10334000 的家园物品)
//	mode=2 材料仓库 -> 普通背包:arg1=itemId
//
// 成功回 [1],随后推材料袋 2086(mode=1 还要推一次普通背包快照);失败回 [0] 并同样推材料袋。
func dnlMoveItem(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 25 || len(env.plain) < 10 {
		return nil
	}
	mode := env.plain[0]
	arg1 := binary.LittleEndian.Uint32(env.plain[1:5])
	count := binary.LittleEndian.Uint32(env.plain[5:9])
	lastByte := env.plain[9]
	if count == 0 || count > 99999 {
		if err := dnlMoveAck(env, false); err != nil {
			return err
		}
		return dnlSendMaterialBag(env)
	}
	ok := false
	switch mode {
	case 2:
		ok = dnlMoveWarehouseToBag(env, arg1, count)
	case 1:
		ok = dnlMoveBagToWarehouse(env, arg1, count)
	default:
		env.log("dnl_move_unknown_mode", map[string]any{"mode": mode, "arg1": arg1, "count": count, "last": lastByte})
	}
	env.log("dnl_move_result", map[string]any{"mode": mode, "arg1": arg1, "count": count, "last": lastByte, "ok": ok})
	if err := dnlMoveAck(env, ok); err != nil {
		return err
	}
	if err := dnlSendMaterialBag(env); err != nil {
		return err
	}
	if ok && mode == 1 {
		return dnlSendBags(env)
	}
	return nil
}
