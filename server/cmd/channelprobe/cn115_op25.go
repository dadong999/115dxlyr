package main

import "encoding/binary"

// cn115CompoundFailure 是 CompoundItemCn115.Failure(19) 按 8 字节对齐后的回包:
// [0, 19, 0] + 5 个零字节。
var cn115CompoundFailure = []byte{0, 19, 0, 0, 0, 0, 0, 0}

func init() { registerCn115Proto(25, cn115Op25CompoundItem) }

// cn115Op25CompoundItem mirrors Cn115CompoundItemHandler (C25 背包配方合成):
//
//	frame 29B; body 16B: i32 slot, u8 kind(=0), u16 count(@5), i32 context(@7), i32 option(@11)
//	失败统一回 CompoundItemCn115.Failure(19), 回复体按 8 字节对齐。
//
// Go 侧没有接入 PVF 配方合成(EquipmentRecipes),正常路径与 C# 失败分支一致:
// 校验请求形状后回失败体,不扣任何材料。
func cn115Op25CompoundItem(env compatOpEnv) error {
	if env.role == nil || len(env.raw) != 29 {
		return nil
	}
	body := env.plain
	if len(body) != 16 || body[4] != 0 {
		env.log("cn115_compound_rejected", map[string]any{"reason": "bad_request"})
		return env.send(1, 25, cn115CompoundFailure)
	}
	slot := int32(binary.LittleEndian.Uint32(body[0:4]))
	count := binary.LittleEndian.Uint16(body[5:7])
	if slot < 0 || slot > 32767 || count == 0 {
		env.log("cn115_compound_rejected", map[string]any{"reason": "bad_slot_or_count", "slot": slot, "count": count})
		return env.send(1, 25, cn115CompoundFailure)
	}
	if !env.town() {
		env.log("cn115_compound_rejected", map[string]any{"reason": "not_town"})
		return env.send(1, 25, cn115CompoundFailure)
	}
	env.log("cn115_compound_unavailable", map[string]any{"slot": slot, "count": count})
	return env.send(1, 25, cn115CompoundFailure)
}
