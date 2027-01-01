package main

import "context"

func init() { registerCn115Proto(2255, cn115Op2255SkillPreference) }

// cn115Op2255SkillPreference mirrors Cn115SkillPreferencesHandler (C2255):
// 与 C2257 一样属于"装备技能偏好静默保存":C# 只把 body 写入角色存档,
// 不回复任何帧(空回复会让客户端报 C217 读越界)。
// 这里落到 CompatWrite 的 skill.pref.2255 键,与 1905/2257 的兼容处理一致。
func cn115Op2255SkillPreference(env compatOpEnv) error {
	if env.role == nil || env.store == nil {
		return nil
	}
	if len(env.raw) < 17 || len(env.raw) > 65549 {
		return nil
	}
	if err := env.store.CompatWrite(context.Background(), env.roleID(), "skill.pref.2255", env.plain); err != nil {
		env.log("cn115_skill_pref_error", map[string]any{"op": 2255, "error": err.Error()})
		return nil
	}
	env.log("compat_skill_pref_saved", map[string]any{"op": 2255, "silent": true})
	return nil
}
