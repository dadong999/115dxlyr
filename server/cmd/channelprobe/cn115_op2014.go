package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2014, compatOp2014OptionTransfer) }

func compatOp2014OptionTransfer(env compatOpEnv) error {
	env.log("compat_option_transfer_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail8(19))
}
