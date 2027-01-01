package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2084, compatOp2084StartReject) }

func compatOp2084StartReject(env compatOpEnv) error {
	env.log("compat_seon_start_rejected", nil)
	return env.send(1, env.op, gamewire.LegionFailure(1))
}
