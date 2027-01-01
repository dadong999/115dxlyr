package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2363, compatOp2363ArmoryExtraction) }

func compatOp2363ArmoryExtraction(env compatOpEnv) error {
	env.log("compat_armory_extraction_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail8(1))
}
