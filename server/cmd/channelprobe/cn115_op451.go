package main

import "encoding/binary"

func init() { registerCn115Proto(451, cn115Op451AvatarOptionBox) }

// cn115AvatarOptionFailure 是 Cn110AvatarOptionBox.Failure(error):
// 8 字节 [0, errLo, errHi, 0, 0, 0, 0, 0]。
func cn115AvatarOptionFailure(errCode uint16) []byte {
	body := make([]byte, 8)
	binary.LittleEndian.PutUint16(body[1:3], errCode)
	return body
}

// cn115Op451AvatarOptionBox mirrors Cn110AvatarOptionBox (C451 装扮属性变更箱):
//
//	frame 必须 29B; body 16B: i16 boxSlot(@0), u32 boxItem(@2), u16 location(@6, 0 或 2),
//	i16 slot(@8), u32 item(@10), u8 option(@14)。
//	非法请求回 Failure(17);合法但服务/物品不满足回 C# 对应的错误码(本实现同 17)。
func cn115Op451AvatarOptionBox(env compatOpEnv) error {
	if env.role == nil || len(env.raw) != 29 {
		return nil
	}
	body := env.plain
	valid := len(body) == 16
	if valid {
		boxSlot := int16(binary.LittleEndian.Uint16(body[0:2]))
		boxItem := binary.LittleEndian.Uint32(body[2:6])
		location := binary.LittleEndian.Uint16(body[6:8])
		slot := int16(binary.LittleEndian.Uint16(body[8:10]))
		item := binary.LittleEndian.Uint32(body[10:14])
		free := boxSlot == -1 && boxItem == 0xffffffff
		valid = (free || (boxSlot >= 0 && boxItem != 0 && boxItem <= 0x7fffffff)) &&
			(location == 0 || location == 2) && slot >= 0 && item != 0 && item <= 0x7fffffff
	}
	env.log("cn115_avatar_option_unavailable", map[string]any{"valid": valid})
	if !env.town() {
		return env.send(1, 451, cn115AvatarOptionFailure(17))
	}
	return env.send(1, 451, cn115AvatarOptionFailure(17))
}
