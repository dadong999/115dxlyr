package main

func init() { registerCn115Proto(1677, cn115Op1677FriendRefresh) }

// cn115Op1677FriendRefresh mirrors Cn115NativeFriends (C1677 好友列表刷新):
// 只有 13B 空体且角色在城镇时才触发 SyncAsync(force=true, 会先发 1363 再发
// 1364/1365)。Go 没有好友关系存储,列表恒为空,按 C# 同样不发空名单、只记事件。
func cn115Op1677FriendRefresh(env compatOpEnv) error {
	if env.role == nil || len(env.raw) != 13 || !env.town() {
		return nil
	}
	env.log("cn115_friend_refresh_empty", map[string]any{"role": env.role.ID})
	return nil
}
