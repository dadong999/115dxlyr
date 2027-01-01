package main

import "encoding/binary"

func init() { registerCn115Proto(30, cn115Op30ProficiencyUse) }

// cn115Op30ProficiencyUse mirrors Cn115ProficiencyUseHandler (C30 荣誉经验胶囊):
//
//	frame 29B; body 16B: i16 slot(@0), u8 count(@2), 其余字节必须为 0。
//	成功 16B: [1, slot lo, slot hi, 0x1A, 0...]; 失败统一 16 个零字节。
//
// Go 未接熟练度等级曲线(Cn115ProficiencyLeveling),按 C# 失败分支回 16 个零字节。
func cn115Op30ProficiencyUse(env compatOpEnv) error {
	if env.role == nil || len(env.raw) != 29 {
		return nil
	}
	body := env.plain
	var slot int16
	var count byte
	zeroTail := false
	if len(body) >= 3 {
		slot = int16(binary.LittleEndian.Uint16(body[0:2]))
		count = body[2]
		zeroTail = true
		for _, b := range body[3:] {
			if b != 0 {
				zeroTail = false
				break
			}
		}
	}
	env.log("cn115_proficiency_use", map[string]any{
		"slot": slot, "count": count, "valid": len(body) == 16 && slot >= 0 && count != 0 && zeroTail,
	})
	return env.send(1, 30, make([]byte, 16))
}
