package main

func init() { registerCn115Proto(1434, cn115Op1434FriendRemove) }

// cn115Op1434FriendRemove mirrors Cn115NativeFriends (C1434 删除好友):
// body 偏移 0 起 1 字节前缀(offset=1)后跟 name 字段;找不到唯一匹配回 [0,1]。
// Go 未接好友关系存储,按 C# 分支回 [0,1];形状非法时静默。
func cn115Op1434FriendRemove(env compatOpEnv) error {
	if env.role == nil || len(env.raw) <= 13 || len(env.raw) > 1037 {
		return nil
	}
	body := env.plain
	offset := 1
	first := cn115FriendField(body, &offset)
	if first == nil {
		return nil
	}
	env.log("cn115_friend_remove_unavailable", map[string]any{"name": string(first)})
	return cn115FriendMismatch(env, 1434)
}
