package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2473, compatOp2473MichaelaUpgrade) }

func compatOp2473MichaelaUpgrade(env compatOpEnv) error {
	env.log("compat_michaela_upgrade_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail16(19))
}
