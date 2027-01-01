package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(549, compatOp549CargoTransport) }

func compatOp549CargoTransport(env compatOpEnv) error {
	env.log("compat_cargo_transport_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail16(1))
}
