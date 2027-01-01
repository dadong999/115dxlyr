package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2008, compatOp2008StartReject) }

func compatOp2008StartReject(env compatOpEnv) error {
	env.log("compat_castle_start_rejected", nil)
	return env.send(1, env.op, gamewire.DungeonStartFailure23(1, 0, [4]int32{}))
}
