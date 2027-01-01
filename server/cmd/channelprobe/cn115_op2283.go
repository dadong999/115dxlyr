package main

import (
	"encoding/binary"
)

func init() { registerCn115Proto(2283, compatOp2283DreamTowerScore) }

func compatOp2283DreamTowerScore(env compatOpEnv) error {
	state := compatDreamTowerState{Month: compatDreamTowerMonth()}
	env.load("dreamtower.state", &state)
	if state.Month != compatDreamTowerMonth() {
		state = compatDreamTowerState{Month: compatDreamTowerMonth()}
	}
	var score uint64
	if len(env.plain) >= 8 {
		score = binary.LittleEndian.Uint64(env.plain)
	}
	updated := false
	if score > state.Score {
		state.Score = score
		updated = true
	}
	if updated {
		if err := env.save("dreamtower.state", state); err != nil {
			env.log("compat_dreamtower_save_error", map[string]any{"error": err.Error()})
		}
	}
	env.log("compat_dreamtower_score", map[string]any{"score": score, "best": state.Score})
	return env.send(0, 2626, compatDreamTowerSnapshot(env))
}
