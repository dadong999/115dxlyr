package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2393, paradoxBoardOpen) }

func paradoxBoardOpen(env compatOpEnv) error {
	if !paradoxGuard(env, 2393, []int{21, 29}) {
		return nil
	}
	st, _, err := paradoxState(env)
	if err != nil {
		return env.send(1, 2393, []byte{0, 22, 0})
	}
	requested := gamewire.ParadoxBoardOpenSelector(env.plain)
	if err := env.send(1, 2393, []byte{1, requested, 0, 0, 0, 0}); err != nil {
		return err
	}
	env.log("paradox_board_open", map[string]any{"region": st.Region, "preset": st.Preset, "selector": requested})
	return paradoxSendProjection(env, st, requested, nil)
}
