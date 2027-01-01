package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2065, compatOp2065StartReject) }

func compatOp2065StartReject(env compatOpEnv) error {
	env.log("compat_totalwar_start_rejected", nil)
	return env.send(1, env.op, gamewire.TotalWarStartFailure(1, 0, [4]int32{}))
}
