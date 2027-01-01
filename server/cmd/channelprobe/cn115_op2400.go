package main

import (
	"context"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2400, paradoxShortcutMove) }

func paradoxShortcutMove(env compatOpEnv) error {
	if !paradoxGuard(env, 2400, []int{21, 29}) {
		return nil
	}
	st, role, err := paradoxState(env)
	if err != nil {
		return env.send(1, 2400, []byte{0, 22, 0})
	}
	next := int(gamewire.ParadoxRelicSlot(env.plain))
	if next < 0 || next >= catalog.ParadoxRegions {
		return env.send(1, 2400, []byte{0, 22, 0})
	}
	if next != st.Region {
		st.Region = next
		st.Preset = int(time.Now().UnixNano()) % catalog.ParadoxPresets
		st.Visible = characters.ParadoxInitialVisible
		st.Cleared = 0
	}
	st.Bookmark = next
	if err := env.store.ParadoxSave(context.Background(), role, st); err != nil {
		return env.send(1, 2400, []byte{0, 22, 0})
	}
	env.log("paradox_shortcut_move", map[string]any{"region": st.Region})
	if err := env.send(1, 2400, []byte{1, 0, 0, 0, 0, byte(next)}); err != nil {
		return err
	}
	return paradoxSendProjection(env, st, 0, nil)
}
