package main

func init() { registerCn115Proto(649, cn115Op649KnightShields) }

// cn115Op649KnightShields mirrors Cn115KnightShieldsHandler (C649 骑士盾收藏):
// C# 解析收藏请求,成功回 cat1 C649 结果并随后下发收藏同步;请求被拒时
// 只记日志并下发同步、不回 ACK。Go 未接骑士盾收藏存档,按 C# 拒绝分支:
// 记录事件后静默(不下发 ACK)。
func cn115Op649KnightShields(env compatOpEnv) error {
	if env.role == nil || len(env.raw) < 13 {
		return nil
	}
	env.log("cn115_knight_shields_unavailable", map[string]any{"len": len(env.plain)})
	return nil
}
