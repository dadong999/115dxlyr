package main

func init() { registerCn115Proto(211, cn115Op211DisguiseActivate) }

// cn115Op211DisguiseActivate mirrors Cn115DisguiseHandler (C211 变身药水激活):
// frame 必须 29B;body 为变身请求(ParseDisguise)。C# 只有找到已提交且未过期的
// 变身药水使用记录才下发装扮(CN115Disguises.SendAsync),否则只记日志、不回复。
// Go 未接变身药水使用记录,按 C# 未命中分支:记事件后静默。
func cn115Op211DisguiseActivate(env compatOpEnv) error {
	if env.role == nil || len(env.raw) != 29 {
		return nil
	}
	env.log("cn115_disguise_activate_unavailable", map[string]any{"len": len(env.plain)})
	return nil
}
