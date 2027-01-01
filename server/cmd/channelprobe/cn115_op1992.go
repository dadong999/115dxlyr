package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1992, compatOp1992StartReject) }

func compatOp1992StartReject(env compatOpEnv) error {
	env.log("compat_asrahan_pre_start_rejected", nil)
	return env.send(1, env.op, gamewire.LegionFailure(1))
}
