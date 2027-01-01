package main

import (
	"context"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2387, compatOp2387Representative) }

func compatOp2387Representative(env compatOpEnv) error {
	if len(env.plain) < 3 {
		return env.send(1, 2387, gamewire.CompatFail3(1))
	}
	usePreset := env.plain[1]
	preset := env.plain[2]
	if usePreset > 1 || (usePreset == 0 && preset != 0) || (usePreset == 1 && preset == 0) {
		return env.send(1, 2387, gamewire.CompatFail3(1))
	}
	if env.role != nil && env.store != nil {
		_ = env.store.CompatWrite(context.Background(), env.roleID(), "represent.preset", []byte{usePreset, preset})
	}
	env.log("compat_representative_saved", map[string]any{"use_preset": usePreset, "preset": preset})
	return env.send(1, 2387, []byte{1})
}
