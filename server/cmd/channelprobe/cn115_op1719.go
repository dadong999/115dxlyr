package main

import (
	"encoding/binary"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1719, compatEliteCompanion) }

type compatEliteState struct {
	Mode  uint16  `json:"mode"`
	Slots []int32 `json:"slots"`
}

func compatEliteCompanion(env compatOpEnv) error {
	if env.role == nil || len(env.plain) < 39 {
		return nil
	}
	mode := binary.LittleEndian.Uint16(env.plain[1:])
	var chosen []int32
	for i := 0; i < 4; i++ {
		slot := int32(binary.LittleEndian.Uint32(env.plain[23+i*4:]))
		if slot >= 0 && len(chosen) < 3 {
			chosen = append(chosen, slot)
		}
	}
	state := compatEliteState{Mode: mode, Slots: chosen}
	_ = env.save("elite.companion", state)
	compacted := [3]int32{-1, -1, -1}
	copy(compacted[:], chosen)
	if err := env.send(0, 1754, gamewire.EliteSelection522(mode, compacted)); err != nil {
		return err
	}
	env.log("compat_elite_companion_selected", map[string]any{"mode": mode, "slots": chosen})
	return env.send(1, 1719, []byte{1, 0, 0, 0, 0, 0, 0, 0})
}
