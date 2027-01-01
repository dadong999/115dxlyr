package main

import (
	"context"
	"time"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(527, compatCubeContract) }

type compatCubeState struct {
	Selection byte   `json:"selection"`
	AtMs      int64  `json:"at_ms"`
	Material  uint32 `json:"material"`
	Count     uint32 `json:"count"`
}

func compatCubeContract(env compatOpEnv) error {
	opaque, selection, err := gamewire.ParseCubeContract(env.plain)
	if err != nil || env.role == nil || env.cube == nil {
		return env.send(1, 527, gamewire.CompatFail16(19))
	}
	if selection != 0xff && int(selection) >= len(env.cube.Choices) {
		return env.send(1, 527, gamewire.CompatFail16(19))
	}
	state := compatCubeState{Selection: 0xff}
	if env.load("cube.contract", &state) {
		// loaded JSON state
	}
	if raw, ok, _ := env.store.CompatRead(context.Background(), env.roleID(), "cube.contract"); ok && len(raw) == 1 {
		state.Selection = raw[0]
		state.AtMs = 0
	}
	nowMs := time.Now().UnixMilli()
	if state.Selection != selection && state.AtMs != 0 && env.cube.SelectionCooldownMs > 0 && nowMs-state.AtMs < int64(env.cube.SelectionCooldownMs) {
		env.log("compat_cube_contract_cooldown", map[string]any{"selection": selection, "remaining_ms": int64(env.cube.SelectionCooldownMs) - (nowMs - state.AtMs)})
		return env.send(1, 527, gamewire.CompatFail16(19))
	}
	state.Selection, state.AtMs = selection, nowMs
	state.Material, state.Count = 0, 0
	if selection != 0xff && int(selection) < len(env.cube.Choices) {
		choice := env.cube.Choices[selection]
		state.Material, state.Count = choice.Material, choice.Count
	}
	if err := env.save("cube.contract", state); err != nil {
		env.log("compat_cube_contract_error", map[string]any{"error": err.Error()})
		return env.send(1, 527, gamewire.CompatFail16(19))
	}
	if err := env.send(1, 527, gamewire.CubeContractReply(opaque, selection)); err != nil {
		return err
	}
	env.log("compat_cube_contract_selected", map[string]any{"selection": selection, "choices": len(env.cube.Choices)})
	return env.send(0, 889, gamewire.CubeContractSnapshot(0, selection))
}
