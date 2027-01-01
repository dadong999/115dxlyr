package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1737, compatOp1737StartReject) }

func compatOp1737StartReject(env compatOpEnv) error {
	env.log("compat_oculus_start_rejected", nil)
	return env.send(1, env.op, gamewire.LegionFailure(1))
}
