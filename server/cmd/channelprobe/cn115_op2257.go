package main

import (
	"context"
)

func init() { registerCn115Proto(2257, compatOp2257SkillPref) }

func compatOp2257SkillPref(env compatOpEnv) error {
	if env.role == nil || env.store == nil {
		return nil
	}
	_ = env.store.CompatWrite(context.Background(), env.roleID(), "skill.pref.2257", env.plain)
	env.log("compat_skill_pref_saved", map[string]any{"op": env.op, "silent": true})
	return nil
}
