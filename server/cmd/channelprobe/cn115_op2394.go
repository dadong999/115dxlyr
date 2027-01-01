package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2394, paradoxInvestigation) }

func paradoxInvestigation(env compatOpEnv) error {
	if !paradoxGuard(env, 2394, []int{21, 29}) {
		return nil
	}
	st, _, err := paradoxState(env)
	if err != nil {
		return env.send(1, 2394, []byte{0, 22, 0})
	}
	page := 0
	if len(env.plain) >= 2 {
		page = int(env.plain[1])
	} else if len(env.plain) == 1 {
		page = int(env.plain[0])
	}
	if page > 7 {
		page = 0
	}
	body := gamewire.ParadoxInvestigationInfo(byte(page), st.Region, st.Cleared, nil)
	return env.send(1, 2394, body)
}
