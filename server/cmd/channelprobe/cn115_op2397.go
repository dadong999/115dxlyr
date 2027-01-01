package main

import (
	"context"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2397, paradoxRefresh) }

func paradoxRefresh(env compatOpEnv) error {
	if !paradoxGuard(env, 2397, []int{21, 29}) {
		return nil
	}
	st, role, err := paradoxState(env)
	if err != nil {
		return env.send(1, 2397, []byte{0})
	}
	if len(env.plain) != 8 && len(env.plain) != 16 {
		return env.send(1, 2397, []byte{0})
	}
	selector := byte(0)
	if len(env.plain) >= 2 && env.plain[0] == 0 {
		// 切换区域:进入新区域时重置该区棋盘。
		next := int(env.plain[1])
		if next != st.Region && next >= 0 && next < catalog.ParadoxRegions {
			st.Region = next
			st.Preset = int(time.Now().UnixNano()) % catalog.ParadoxPresets
			st.Visible = characters.ParadoxInitialVisible
			st.Cleared = 0
			if err := env.store.ParadoxSave(context.Background(), role, st); err != nil {
				return env.send(1, 2397, []byte{0})
			}
		}
	} else {
		selector = gamewire.ParadoxForRefresh(env.plain, st.Region)
	}
	env.log("paradox_refresh", map[string]any{"region": st.Region, "selector": selector})
	if err := env.send(1, 2397, []byte{1}); err != nil {
		return err
	}
	return paradoxSendProjection(env, st, selector, nil)
}
