package main

import "encoding/binary"

func init() { registerCn115Proto(102, cn115Op102CreatureHatch) }

// cn115Op102CreatureHatch mirrors Cn110CreatureHatchHandler (C102 宠物蛋孵化):
//
//	frame 29B; body 16B: u8 space(@0, 必须 7), u16 slot(@1, <=319), 其余字节必须为 0。
//	成功回 [1]; 失败回 [0,0,0]。
//
// Go 未接宠物蛋(PVF egg)孵化事务,校验请求形状后按 C# 失败分支回 [0,0,0]。
func cn115Op102CreatureHatch(env compatOpEnv) error {
	if env.role == nil || len(env.raw) != 29 {
		return nil
	}
	body := env.plain
	valid := len(body) == 16 && body[0] == 7
	if valid {
		slot := binary.LittleEndian.Uint16(body[1:3])
		valid = slot <= 319
		for _, b := range body[3:] {
			if b != 0 {
				valid = false
				break
			}
		}
	}
	env.log("cn115_creature_hatch_rejected", map[string]any{"valid": valid})
	return env.send(1, 102, []byte{0, 0, 0})
}
