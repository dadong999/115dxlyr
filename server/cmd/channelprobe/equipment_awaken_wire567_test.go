package main

import (
	"bytes"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
	"encoding/binary"
	"testing"
)

func TestNativeWornAwakening567ActorDetailAndInventory(t *testing.T) {
	// Exact primer definitions and slots of the fresh non-legacy stage84 rows.
	epic := catalog.Item{ID: 100401606, Kind: "[primer]", MinimumLevel: 115, Source: catalog.Script{Cells: []pvf.Token{{Type: 3, Text: "[rarity]"}, {Type: 0, Value: 4}}}}
	primeval := catalog.Item{ID: 100401607, Kind: "[primer]", MinimumLevel: 115, Source: catalog.Script{Cells: []pvf.Token{{Type: 3, Text: "[rarity]"}, {Type: 0, Value: 8}}}}
	amulet := catalog.Item{ID: 100301847, Kind: "[amulet]", MinimumLevel: 115}
	defs := map[uint32]catalog.Item{epic.ID: epic, primeval.ID: primeval, amulet.ID: amulet}
	prev, prevGear := itemByTemplate, oathSet567.gear
	oathSet567.gear = nil
	itemByTemplate = func(id uint32) (catalog.Item, bool) { x, ok := defs[id]; return x, ok }
	t.Cleanup(func() { itemByTemplate, oathSet567.gear = prev, prevGear })
	items := []characters.Item{}
	// Native nonlegacy transformed instances, with all eight actual equipped
	// epic primers and all three primeval sockets. The latter have no level.
	add := func(slot uint16, def catalog.Item, level byte) characters.Item {
		raw := gamewire.EquipmentRecord(slot, def.ID, 0)
		raw[123] = 0x80
		raw[197] = level
		return characters.Item{ID: int64(slot) + 1000, Space: 3, Slot: slot, Template: def.ID, State: bytes.Clone(raw[:])}
	}
	items = append(items, add(19, amulet, 3))
	for slot := uint16(38); slot <= 48; slot++ {
		if slot <= 45 {
			items = append(items, add(slot, epic, 3))
		} else {
			items = append(items, add(slot, primeval, 0))
		}
	}
	avatarTemplate, err := gamewire.UserInfoAddition565(1, map[string]float32{"[hp max]": 520, "[mp max]": 480})
	if err != nil {
		t.Fatal(err)
	}
	before := bytes.Clone(avatarTemplate)
	rows := spaceRowsFor(items, 3)
	section, err := gamewire.EquipmentDetailSection(rows)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := equipmentDetailBody(avatarTemplate, 1, items, [2][]gamewire.Skill{}, 12345)
	if err != nil {
		t.Fatal(err)
	}
	start := gamewire.ActorDetail565EquipmentOffset
	if !bytes.Equal(detail[start:start+len(section)-1], section[:len(section)-1]) || !bytes.Equal(avatarTemplate, before) {
		t.Fatal("actor detail did not keep the complete native equipment section")
	}
	rawInventory := gamewire.SpaceItemUpdate(3, rows)
	for i, it := range items {
		if rows[i].LegacyImported || rows[i].NativeAwakeningAllowed != (it.State[197] != 0) || !bytes.Contains(rawInventory, it.State) {
			t.Fatalf("wrong source eligibility for slot %d", it.Slot)
		}
		offset := start + 1 + i*134 + 49 + 67
		if detail[offset] != it.State[197] {
			t.Fatalf("slot %d projected %d want %d", it.Slot, detail[offset], it.State[197])
		}
	}
	// Non-primeval slots 46..48 may also hold an eligible ordinary primer.
	for slot := uint16(46); slot <= 48; slot++ {
		valid := add(slot, epic, 3)
		if _, err := equipmentDetailBody(avatarTemplate, 1, []characters.Item{valid}, [2][]gamewire.Skill{}, 0); err != nil {
			t.Fatalf("valid ordinary primer slot %d: %v", slot, err)
		}
		for _, bad := range []characters.Item{add(slot, primeval, 3), add(slot, epic, 4), add(slot, amulet, 1), add(49, epic, 3)} {
			rows := spaceRowsFor([]characters.Item{bad}, 3)
			if len(rows) != 1 || rows[0].NativeAwakeningAllowed {
				t.Fatal("unverified source accepted")
			}
			if _, err := equipmentDetailBody(avatarTemplate, 1, []characters.Item{bad}, [2][]gamewire.Skill{}, 0); err == nil {
				t.Fatal("encoded unverified state")
			}
		}
	}
	// StoredItemRecord overlays the raw template, but it must not establish
	// source eligibility if the actual saved state belongs to another item.
	bad := add(38, epic, 3)
	binary.LittleEndian.PutUint32(bad.State[2:6], primeval.ID)
	if _, err := equipmentDetailBody(avatarTemplate, 1, []characters.Item{bad}, [2][]gamewire.Skill{}, 0); err == nil {
		t.Fatal("stale saved template established native eligibility")
	}
}
