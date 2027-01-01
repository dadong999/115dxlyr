package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1852, compatOp1852StartReject) }

func compatOp1852StartReject(env compatOpEnv) error {
	env.log("compat_black_purgatory_start_rejected", nil)
	return env.send(1, env.op, gamewire.LegionFailure(1))
}
