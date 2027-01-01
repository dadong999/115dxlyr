package main

import (
	"context"
	"fmt"

	"dnflocal/internal/catalog"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2395, paradoxDiscover) }

func paradoxDiscover(env compatOpEnv) error {
	if !paradoxGuard(env, 2395, []int{21, 29}) {
		return nil
	}
	st, role, err := paradoxState(env)
	if err != nil {
		return env.send(1, 2395, []byte{0, 22, 0})
	}
	selector, area, cell := gamewire.ParseParadoxDiscover(env.plain)
	if area < 0 || area >= catalog.ParadoxAreas || cell < 0 || cell >= catalog.ParadoxCells {
		return env.send(1, 2395, []byte{0, 22, 0})
	}
	bit := int64(1) << uint(area*catalog.ParadoxCells+cell)
	accepted := false
	notice := ""
	switch {
	case st.Visible&bit != 0:
		accepted = true
		notice = fmt.Sprintf("已揭示%d区%d格。", area+1, cell)
	case st.DiscoveryTickets <= 0:
		notice = "调查券不足。"
	case cell == catalog.ParadoxCenter:
		notice = "中心节点无需调查。"
	default:
		accepted = true
		st.Visible |= bit
		st.DiscoveryTickets--
		notice = fmt.Sprintf("揭示%d区%d格。", area+1, cell)
	}
	if accepted {
		if def, ok := catalog.ParadoxCellAt(st.Region, st.Preset, area, cell); ok {
			notice += paradoxCellLabel(area, cell, def)
		}
	}
	if !accepted {
		paradoxNotice(env, notice)
		return env.send(1, 2395, []byte{0, 22, 0})
	}
	if err := env.store.ParadoxSave(context.Background(), role, st); err != nil {
		return env.send(1, 2395, []byte{0, 22, 0})
	}
	env.log("paradox_discover", map[string]any{"area": area, "cell": cell, "tickets": st.DiscoveryTickets, "notice": notice})
	if err := env.send(1, 2395, []byte{1, 0, 0, 0, 0, byte(area), byte(cell)}); err != nil {
		return err
	}
	disc := [2]byte{byte(area), byte(cell)}
	return paradoxSendProjection(env, st, selector, &disc)
}
