package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2364, compatOp2364DiregieUpgrade) }

func compatOp2364DiregieUpgrade(env compatOpEnv) error {
	env.log("compat_diregie_upgrade_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail3(19))
}
