package main

import (
	"context"
	"encoding/binary"
	"fmt"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(857, compatSkinSlot) }

func compatSkinSlot(env compatOpEnv) error {
	source, slot, err := gamewire.ParseSkinSlot(env.plain)
	if err != nil || env.role == nil {
		return env.send(1, 857, gamewire.SkinSlotResult(11, 1))
	}
	key := fmt.Sprintf("skin.slot.%d", slot)
	if source == -1 {
		_ = env.store.CompatDelete(context.Background(), env.roleID(), key)
	} else {
		v := make([]byte, 2)
		binary.LittleEndian.PutUint16(v, uint16(source))
		if err := env.store.CompatWrite(context.Background(), env.roleID(), key, v); err != nil {
			env.log("compat_skin_slot_error", map[string]any{"error": err.Error()})
		}
	}
	env.log("compat_skin_slot", map[string]any{"slot": slot, "source": source})
	return env.send(1, 857, gamewire.SkinSlotResult(slot, 0))
}
