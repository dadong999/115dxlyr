package main

import (
	"context"
)

func init() { registerCn115Proto(2258, compatOp2258SkillPref) }

func compatOp2258SkillPref(env compatOpEnv) error {
	if env.role == nil || env.store == nil {
		return nil
	}
	_ = env.store.CompatWrite(context.Background(), env.roleID(), "skill.pref.2258", env.plain)
	// Cn110SkillReplayR141.Success() == [1]
	return env.send(1, env.op, []byte{1})
}
