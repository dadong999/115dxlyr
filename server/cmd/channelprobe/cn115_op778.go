package main

import (
	"context"
)

func init() { registerCn115Proto(778, compatOp778SkillPref) }

func compatOp778SkillPref(env compatOpEnv) error {
	if env.role == nil || env.store == nil {
		return nil
	}
	if err := env.store.CompatWrite(context.Background(), env.roleID(), "skill.pref.778", env.plain); err != nil {
		env.log("compat_skill_pref_error", map[string]any{"error": err.Error()})
	}
	env.log("compat_skill_pref_saved", map[string]any{"op": env.op})
	return env.send(1, env.op, []byte{1, 0, 0, 0, 0, 0, 0, 0})
}
