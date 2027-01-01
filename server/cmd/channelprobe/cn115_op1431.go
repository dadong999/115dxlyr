package main

import "encoding/binary"

func init() { registerCn115Proto(1431, cn115Op1431FriendInvite) }

// cn115FriendField 按 Cn115NativeFriends.HandleAsync 的 Field() 读取一个
// "i32 长度 + 字节" 字段(长度 0..64)。offset 前移;失败返回 nil。
func cn115FriendField(body []byte, offset *int) []byte {
	if len(body)-*offset < 4 {
		return nil
	}
	n := int(int32(binary.LittleEndian.Uint32(body[*offset : *offset+4])))
	*offset += 4
	if n < 0 || n > 64 || n > len(body)-*offset {
		return nil
	}
	value := body[*offset : *offset+n]
	*offset += n
	return value
}

// cn115FriendMismatch 是 C# 在"找不到唯一匹配好友"时回的失败体 [0,1]。
func cn115FriendMismatch(env compatOpEnv, op uint16) error {
	return env.send(1, op, []byte{0, 1})
}

// cn115Op1431FriendInvite mirrors Cn115NativeFriends (C1431 好友邀请):
//
//	body: name 字段(邀请者) + name 字段(被邀请者), 之后还需至少 18 字节;
//	只有在线且可选中的唯一目标才成功,否则回 [0,1]。
//	Go 没有好友关系存储(cn110_character_pal_r31),找不到候选,按 C# 的
//	candidates.Length != 1 分支回 [0,1];请求形状不合法时与 C# 一样静默。
func cn115Op1431FriendInvite(env compatOpEnv) error {
	if env.role == nil || len(env.raw) <= 13 || len(env.raw) > 1037 {
		return nil
	}
	body := env.plain
	offset := 0
	first := cn115FriendField(body, &offset)
	if first == nil {
		return nil
	}
	second := cn115FriendField(body, &offset)
	if second == nil || len(body)-offset < 18 {
		return nil
	}
	env.log("cn115_friend_invite_unavailable", map[string]any{"from": string(first), "to": string(second)})
	return cn115FriendMismatch(env, 1431)
}
