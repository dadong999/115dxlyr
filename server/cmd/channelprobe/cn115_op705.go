package main

import (
	"context"
	"encoding/binary"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(705, cn115SortLock) }

// cn115SortLock mirrors Cn110SortLockHandler (C705 lock / C706 unlock). The
// frame is 21 bytes; the body carries the space byte and an i16 slot. Success
// answers [1, space, slotLo, slotHi, 0,0,0,0]; every rejection answers the
// 8-byte failure body with code 19 at offset 1 and the space echoed at
// offset 3.
func cn115SortLock(env compatOpEnv) error {
	if len(env.raw) != 21 || env.role == nil || env.store == nil {
		return nil
	}
	if len(env.plain) < 3 {
		return nil
	}
	space := env.plain[0]
	slot := int16(binary.LittleEndian.Uint16(env.plain[1:3]))
	enabled := env.op == 705
	reply := make([]byte, 8)
	if err := env.store.SetSortLock(context.Background(), env.roleID(), space, slot, enabled); err != nil {
		binary.LittleEndian.PutUint16(reply[1:], 19)
		reply[3] = space
		env.log("cn115_sort_lock_rejected", map[string]any{"space": space, "slot": slot, "enabled": enabled, "error": err.Error()})
		return env.send(1, env.op, reply)
	}
	reply[0] = 1
	reply[1] = space
	binary.LittleEndian.PutUint16(reply[2:], uint16(slot))
	if err := env.send(1, env.op, reply); err != nil {
		return err
	}
	env.log("cn115_sort_lock", map[string]any{"space": space, "slot": slot, "enabled": enabled})
	return cn115RefreshAfterSortLock(env, space)
}

// cn115RefreshAfterSortLock pushes the affected container. Storage spaces are
// owned by the vault session, which re-sends on its own commands, so only the
// main inventory is refreshed here.
func cn115RefreshAfterSortLock(env compatOpEnv, space byte) error {
	if space == 2 || space == 12 || space == 49 {
		env.log("cn115_sort_lock_storage_refresh_deferred", map[string]any{"space": space})
		return nil
	}
	items, err := env.store.Items(context.Background(), env.roleID())
	if err != nil {
		return nil
	}
	gold, err := env.store.Gold(context.Background(), env.roleID())
	if err != nil {
		return nil
	}
	return env.send(0, 13, gamewire.MainInventorySnapshot(items, gold))
}
