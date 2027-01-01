package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1876, compatOp1876RubyCompound) }

func compatOp1876RubyCompound(env compatOpEnv) error {
	if env.role == nil {
		return nil
	}
	slots, err := gamewire.ParseRubyCompound(env.plain)
	if err != nil {
		env.log("compat_ruby_compound_rejected", map[string]any{"error": err.Error()})
		return env.send(1, 1876, gamewire.CompatFail8(1))
	}
	env.log("compat_ruby_compound_denied", map[string]any{"slots": slots})
	return env.send(1, 1876, gamewire.CompatFail8(1))
}
