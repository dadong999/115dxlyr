package main

import (
	"time"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2425, compatOp2425SkyStart) }

type compatSkyState struct {
	State     byte    `json:"state"`
	Route     byte    `json:"route"`
	StartUnix uint32  `json:"start"`
	Accel     uint32  `json:"accel"`
	Weekly    [5]byte `json:"weekly"`
}

func compatOp2425SkyStart(env compatOpEnv) error {
	if env.role == nil {
		return nil
	}
	state := compatSkyState{State: 0, Route: 0xff}
	env.load("sky.explore", &state)
	now := uint32(time.Now().Unix())
	opaque, route, err := gamewire.ParseSkyStart(env.plain)
	if err != nil || route >= 5 {
		return env.send(1, 2425, gamewire.SkyFailure(3))
	}
	_ = opaque
	state.State, state.Route, state.StartUnix, state.Accel = 1, route, now, 0
	_ = env.save("sky.explore", state)
	env.log("compat_sky_start", map[string]any{"route": route})
	if err := env.send(1, 2425, gamewire.SkyStartSuccess(route, now)); err != nil {
		return err
	}
	return env.send(0, 2870, gamewire.SkyInfoBody(state.State, state.Route, state.StartUnix, state.Accel, state.Weekly))
}
