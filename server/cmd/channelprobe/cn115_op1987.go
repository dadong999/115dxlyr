package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1987, compatOp1987StartReject) }

func compatOp1987StartReject(env compatOpEnv) error {
	env.log("compat_meister_start_rejected", nil)
	return env.send(1, env.op, gamewire.MeisterStartFailure(1, [4]int32{}))
}
