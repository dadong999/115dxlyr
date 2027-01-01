package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2426, compatOp2426SkyAccelerate) }

func compatOp2426SkyAccelerate(env compatOpEnv) error {
	if env.role == nil {
		return nil
	}
	state := compatSkyState{State: 0, Route: 0xff}
	env.load("sky.explore", &state)
	_, count, err := gamewire.ParseSkyAccelerate(env.plain)
	if err != nil {
		return env.send(1, 2426, gamewire.SkyFailure(3))
	}
	if state.State != 1 {
		return env.send(1, 2426, gamewire.SkyFailure(19))
	}
	state.Accel += count
	_ = env.save("sky.explore", state)
	env.log("compat_sky_accelerate", map[string]any{"count": count})
	return env.send(1, 2426, gamewire.SkyAccelerateSuccess(count, 0, 0))
}
