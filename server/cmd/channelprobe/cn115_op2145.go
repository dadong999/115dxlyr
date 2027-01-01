package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2145, compatOp2145StartReject) }

func compatOp2145StartReject(env compatOpEnv) error {
	env.log("compat_asrahan_pre_start_rejected", nil)
	return env.send(1, env.op, gamewire.LegionFailure(1))
}
