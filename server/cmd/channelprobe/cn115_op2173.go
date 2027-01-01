package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2173, compatOp2173OptionTransfer) }

func compatOp2173OptionTransfer(env compatOpEnv) error {
	env.log("compat_option_transfer_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail8(19))
}
