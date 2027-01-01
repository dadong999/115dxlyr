package main

import (
	"time"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2282, compatOp2282DreamTowerTown) }

type compatDreamTowerState struct {
	Month  string                    `json:"month"`
	Score  uint64                    `json:"score"`
	Floors [15]compatDreamTowerFloor `json:"floors"`
}

type compatDreamTowerFloor struct {
	Cleared  bool   `json:"cleared"`
	Progress uint32 `json:"progress"`
	Score    int64  `json:"score"`
}

func compatDreamTowerMonth() string {
	return time.Now().UTC().Add(8 * time.Hour).Format("2006-01")
}

func compatDreamTowerSnapshot(env compatOpEnv) []byte {
	state := compatDreamTowerState{Month: compatDreamTowerMonth()}
	env.load("dreamtower.state", &state)
	if state.Month != compatDreamTowerMonth() {
		state = compatDreamTowerState{Month: compatDreamTowerMonth()}
	}
	floors := make([]gamewire.DreamTowerFloor, len(state.Floors))
	for i, f := range state.Floors {
		floors[i] = gamewire.DreamTowerFloor{Cleared: f.Cleared, Progress: f.Progress, Score: f.Score}
	}
	return gamewire.DreamTowerTownInfoBody(state.Score, 1, floors)
}

// sendCubeContractSnapshot mirrors C# Cn115Premiums.SendAsync -> CubeContract.
// SendSnapshotAsync: the persisted 889 selection follows the N66 premium
// duration packets. Sending 889 during character selection before N66 left
// the contract inactive after every relogin. Like C# Current(), the selection
// is only reported while premium type 97 is still active.

func compatOp2282DreamTowerTown(env compatOpEnv) error {
	body := compatDreamTowerSnapshot(env)
	env.log("compat_dreamtower_town_info", nil)
	return env.send(0, 2626, body)
}
