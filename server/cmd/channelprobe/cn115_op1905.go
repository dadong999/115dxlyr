package main

import (
	"context"
)

func init() { registerCn115Proto(1905, compatOp1905SkillPref) }

func compatOp1905SkillPref(env compatOpEnv) error {
	if env.role == nil || env.store == nil {
		return nil
	}
	_ = env.store.CompatWrite(context.Background(), env.roleID(), "skill.pref.1905", env.plain)
	env.log("compat_skill_pref_saved", map[string]any{"op": env.op, "silent": true})
	return nil
}
