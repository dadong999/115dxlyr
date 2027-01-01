package main

func init() { registerCn115Proto(1432, cn115Op1432FriendAccept) }

// cn115Op1432FriendAccept mirrors Cn115NativeFriends (C1432 接受好友申请):
// body 的 name 字段匹配"未接受且非己方发出"的申请;找不到唯一候选回 [0,1]。
// Go 未接好友关系存储,按 C# candidates.Length != 1 分支回 [0,1];形状非法时静默。
func cn115Op1432FriendAccept(env compatOpEnv) error {
	if env.role == nil || len(env.raw) <= 13 || len(env.raw) > 1037 {
		return nil
	}
	body := env.plain
	offset := 0
	first := cn115FriendField(body, &offset)
	if first == nil {
		return nil
	}
	env.log("cn115_friend_accept_unavailable", map[string]any{"name": string(first)})
	return cn115FriendMismatch(env, 1432)
}
