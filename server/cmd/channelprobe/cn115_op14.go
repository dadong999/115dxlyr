package main

func init() { registerCn115Proto(14, cn115Op14PartyWalkout) }

// cn115Op14PartyWalkout mirrors Cn110OrdinaryPartyWalkoutHandler (C14):
// 客户端按座位号请离 AI 假人城镇队伍成员(body[0]=seat, >=8 无效)。
// C# 只有在假人城镇队伍里找到该座位时才回 S14 [1];Go 没有假人队伍,
// 与 C# 无 fallback 的分支一致:不回复、不改变状态,只记录事件。
func cn115Op14PartyWalkout(env compatOpEnv) error {
	if len(env.raw) < 14 || len(env.plain) == 0 {
		return nil
	}
	seat := env.plain[0]
	if seat >= 8 {
		return nil
	}
	env.log("cn115_party_walkout_unavailable", map[string]any{"seat": seat, "reason": "no_companion_party"})
	return nil
}
