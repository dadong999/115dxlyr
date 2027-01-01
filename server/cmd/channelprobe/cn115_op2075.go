package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2075, compatOp2075BakalCraft) }

func compatOp2075BakalCraft(env compatOpEnv) error {
	env.log("compat_bakal_craft_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail8(19))
}
