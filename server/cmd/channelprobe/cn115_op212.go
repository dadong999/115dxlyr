package main

func init() { registerCn115Proto(212, cn115Op212DisguiseClear) }

// cn115Op212DisguiseClear mirrors Cn115DisguiseHandler (C212 解除变身):
// frame 只有两种合法形状:13B 空体,或 29B 且 16B body 全为 0;其他长度 C# 直接 return。
// 清除成功后 C# 下发装扮同步;Go 未接变身记录,校验后记事件、静默。
func cn115Op212DisguiseClear(env compatOpEnv) error {
	if env.role == nil {
		return nil
	}
	if len(env.raw) != 13 {
		if len(env.raw) != 29 {
			return nil
		}
		for _, b := range env.plain {
			if b != 0 {
				return nil
			}
		}
	}
	env.log("cn115_disguise_clear_unavailable", map[string]any{"len": len(env.plain)})
	return nil
}
