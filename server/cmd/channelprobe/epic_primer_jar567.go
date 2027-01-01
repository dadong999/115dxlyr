package main

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
)

func handleEpicPrimerJar567(store *characters.Store, role characters.Role, p []byte, key string, town bool, tickets *catalog.UpgradeTicketCatalog, send func(byte, uint16, []byte) error, event func(map[string]any)) (bool, bool) {
	if len(p) != 8 {
		return false, true
	}
	slot := binary.LittleEndian.Uint16(p[2:])
	item, handled, err := store.TryOpenEpicPrimerJar567(context.Background(), role.ID, slot, key, town && binary.LittleEndian.Uint16(p) == 0 && binary.LittleEndian.Uint32(p[4:]) == 0, tickets)
	if !handled {
		return false, true
	}
	if err != nil {
		event(map[string]any{"kind": "epic_primer_jar_rejected", "role": role.ID, "slot": slot, "error": err.Error()})
		return true, send(1, 27, []byte{0, 10, 0, 0, 0, 0, 0, 0}) == nil
	}
	// Same native C27 physical 212-byte core as the existing lottery path.
	body := make([]byte, 224)
	body[0] = 1
	binary.LittleEndian.PutUint16(body[1:], slot)
	core := gamewire.StoredItemRecord(item)
	copy(body[3:], core[:])
	binary.LittleEndian.PutUint32(body[215:], 1)
	rows, e := store.Items(context.Background(), role.ID)
	gold, ge := store.Gold(context.Background(), role.ID)
	if e != nil || ge != nil || send(1, 27, body) != nil || send(0, 13, gamewire.MainInventorySnapshot(rows, gold)) != nil {
		return true, false
	}
	event(map[string]any{"kind": "epic_primer_jar_opened", "role": role.ID, "slot": slot, "reward": item.Template})
	return true, true
}
