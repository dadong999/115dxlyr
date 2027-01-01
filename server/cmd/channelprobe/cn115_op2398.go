package main

import (
	"context"
	"fmt"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2398, paradoxRelicDecision) }

func paradoxRelicDecision(env compatOpEnv) error {
	if !paradoxGuard(env, 2398, []int{21, 29}) {
		return nil
	}
	st, role, err := paradoxState(env)
	if err != nil {
		return env.send(1, 2398, []byte{0, 22, 0})
	}
	slot := int(gamewire.ParadoxRelicSlot(env.plain))
	if slot < 0 || slot > 2 {
		return env.send(1, 2398, []byte{0, 22, 0})
	}
	notice := "没有待选择的圣物。"
	if st.PendingRelic != 0 {
		st.Relic[slot] = st.PendingRelic
		st.PendingRelic = 0
		if err := env.store.ParadoxSave(context.Background(), role, st); err != nil {
			return env.send(1, 2398, []byte{0, 22, 0})
		}
		notice = fmt.Sprintf("圣物已装备到 %d 号位。", slot+1)
	}
	env.log("paradox_relic", map[string]any{"slot": slot, "notice": notice})
	if err := env.send(1, 2398, []byte{1}); err != nil {
		return err
	}
	_ = env.send(0, 2840, gamewire.ParadoxRelicInfo(st.Relic[0], st.Relic[1], st.Relic[2], st.PendingRelic))
	paradoxNotice(env, notice)
	return nil
}
