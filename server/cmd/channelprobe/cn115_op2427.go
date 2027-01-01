package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2427, compatOp2427SkyReward) }

func compatOp2427SkyReward(env compatOpEnv) error {
	if env.role == nil {
		return nil
	}
	state := compatSkyState{State: 0, Route: 0xff}
	env.load("sky.explore", &state)
	if state.State != 1 {
		return env.send(1, 2427, gamewire.SkyFailure(102))
	}
	state.State = 2
	_ = env.save("sky.explore", state)
	env.log("compat_sky_reward", nil)
	if err := env.send(1, 2427, gamewire.SkyRewardSuccess(nil)); err != nil {
		return err
	}
	return env.send(0, 2870, gamewire.SkyInfoBody(state.State, state.Route, state.StartUnix, state.Accel, state.Weekly))
}
