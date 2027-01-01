package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1539, compatAssaultSelection) }

func compatAssaultSelection(env compatOpEnv) error {
	dungeon, ok := gamewire.ParseAssaultSelection(env.plain)
	if !ok || env.role == nil {
		env.log("compat_assault_rejected", nil)
		return env.send(1, 1539, gamewire.AssaultFailure())
	}
	env.log("compat_assault_selected", map[string]any{"dungeon": dungeon})
	return env.send(1, 1539, gamewire.AssaultSelection(dungeon, 0))
}
