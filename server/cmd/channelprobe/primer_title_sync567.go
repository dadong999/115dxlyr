package main

import (
	"encoding/binary"
	"fmt"
	"sort"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// The C2381 popup currently sees its successful response before the committed
// equipment rows arrive. A genuine C19 equip move instead publishes a narrow
// N14 inventory delta per involved address. Publish only the committed oath
// rows before the C2381 completion, then retain the existing complete refresh.
// The client's title itself is never fabricated or sent as text.
func primerTitleSync567(raw []byte, items []characters.Item, eq *catalog.PVFEquipmentLookup, level byte) ([]gamewire.RaidPacket, error) {
	req, e := parsePrimer567(raw)
	if e != nil {
		return nil, e
	}
	if eq == nil {
		return nil, fmt.Errorf("primer title equipment source unavailable")
	}
	var slots []uint16
	for dst := range req.rows {
		slots = append(slots, dst)
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i] < slots[j] })
	seen := map[uint16]bool{}
	worn := map[uint16]characters.Item{}
	for _, it := range items {
		if it.Space != 3 || !catalog.IsOathSlot(it.Slot) {
			continue
		}
		if seen[it.Slot] {
			return nil, fmt.Errorf("duplicate oath slot")
		}
		seen[it.Slot] = true
		worn[it.Slot] = it
	}
	out := make([]gamewire.RaidPacket, 0, len(slots))
	for _, slot := range slots {
		it, ok := worn[slot]
		def, valid := eq.Item(it.Template)
		if !ok || !valid || it.ID <= 0 || !catalog.OathSlotFits(def, slot, level) {
			return nil, fmt.Errorf("unavailable committed oath slot %d", slot)
		}
		if len(it.State) != 0 && (len(it.State) != 212 || binary.LittleEndian.Uint32(it.State[2:]) != it.Template) {
			return nil, fmt.Errorf("invalid committed oath state")
		}
		// Derive the real identity, including an account-level mist substitution
		// and inherited tuning, from stored equipment, not request preview bytes.
		row := gamewire.InventoryStateRecord(it)
		out = append(out, gamewire.RaidPacket{Kind: 0, ID: 14, Body: gamewire.ItemList(3, []gamewire.ItemRecord{row}, false)})
	}
	return out, nil
}

// Build the complete narrow completion sequence before sending any part.
// Failure responses must not advertise a committed equipment update.
func primerTitleCompletion567(raw []byte, items []characters.Item, eq *catalog.PVFEquipmentLookup, level byte, response []byte) ([]gamewire.RaidPacket, error) {
	if len(response) == 0 || (response[0] != 0 && response[0] != 1) {
		return nil, fmt.Errorf("invalid primer completion result")
	}
	ack := gamewire.RaidPacket{Kind: 1, ID: 2381, Body: response}
	if response[0] == 0 {
		return []gamewire.RaidPacket{ack}, nil
	}
	if len(response) != 8 {
		return nil, fmt.Errorf("invalid successful primer completion size")
	}
	update, e := primerTitleSync567(raw, items, eq, level)
	if e != nil {
		return nil, e
	}
	return append(update, ack), nil
}
