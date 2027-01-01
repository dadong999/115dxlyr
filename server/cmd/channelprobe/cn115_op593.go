package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(593, compatOp593ExpertEnchant) }

func compatOp593ExpertEnchant(env compatOpEnv) error {
	env.log("compat_expert_enchant_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail8(19))
}
