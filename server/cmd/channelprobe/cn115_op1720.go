package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1720, compatOp1720RubyClaim) }

func compatOp1720RubyClaim(env compatOpEnv) error {
	if env.role == nil {
		return nil
	}
	slots, err := gamewire.ParseRubyClaim(env.plain)
	if err != nil {
		env.log("compat_ruby_claim_rejected", map[string]any{"error": err.Error()})
		return env.send(1, 1720, gamewire.CompatFail8(1))
	}
	env.log("compat_ruby_claim_denied", map[string]any{"slots": slots})
	return env.send(1, 1720, gamewire.CompatFail8(1))
}
