package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1725, compatRosterBackground) }

type compatRosterBGState struct {
	Selected [5]gamewire.RosterBackground     `json:"selected"`
	Owned    []gamewire.RosterBackgroundOwned `json:"owned"`
}

func compatRosterBackground(env compatOpEnv) error {
	bg, page, err := gamewire.ParseRosterBackground(env.plain)
	if err != nil {
		env.log("compat_roster_bg_rejected", map[string]any{"error": err.Error()})
		return nil
	}
	state := compatRosterBGState{}
	env.load("roster.background", &state)
	state.Selected[page] = bg
	if err := env.save("roster.background", state); err != nil {
		env.log("compat_roster_bg_save_error", map[string]any{"error": err.Error()})
	}
	env.log("compat_roster_bg_selected", map[string]any{"category": bg.Category, "id": bg.ID, "page": page})
	return env.send(0, 1759, gamewire.RosterBackgroundRestore(state.Selected, state.Owned, 0))
}
