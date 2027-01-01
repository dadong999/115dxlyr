package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2136, compatOp2136OptionCollection) }

func compatOp2136OptionCollection(env compatOpEnv) error {
	env.log("compat_option_collection_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail16(19))
}
