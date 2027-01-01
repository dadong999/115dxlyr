package main

import "encoding/binary"

func init() { registerCn115Proto(490, cn115Op490AvatarDye) }

// cn115Op490AvatarDye mirrors Cn110AvatarDye (C490 装扮染色):
//
//	frame 21 或 29B; body 8 或 16B: i16 dyeSlot(@0), i16 avatarSlot(@2),
//	body[4:] 必须全为 0; 两个 slot 均不得为负。
//	成功体 11B: [1, slot lo, slot hi, len=4, 0,0,0, appearance×4];
//	失败统一回 3 个零字节。
//
// Go 未接染色料消耗与装扮外观存档,校验后按 C# 失败分支回 3 个零字节。
func cn115Op490AvatarDye(env compatOpEnv) error {
	if env.role == nil || (len(env.raw) != 21 && len(env.raw) != 29) {
		return nil
	}
	body := env.plain
	valid := (len(body) == 8 || len(body) == 16) && env.town()
	if valid {
		dye := int16(binary.LittleEndian.Uint16(body[0:2]))
		avatar := int16(binary.LittleEndian.Uint16(body[2:4]))
		if dye < 0 || avatar < 0 {
			valid = false
		}
		for _, b := range body[4:] {
			if b != 0 {
				valid = false
				break
			}
		}
	}
	env.log("cn115_avatar_dye_unavailable", map[string]any{"valid": valid})
	return env.send(1, 490, []byte{0, 0, 0})
}
