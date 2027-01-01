package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2345, compatOp2345ArmoryExtraction) }

func compatOp2345ArmoryExtraction(env compatOpEnv) error {
	env.log("compat_armory_extraction_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail8(1))
}
