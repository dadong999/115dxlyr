package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1740, compatOp1740OptionCollection) }

func compatOp1740OptionCollection(env compatOpEnv) error {
	env.log("compat_option_collection_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail16(19))
}
