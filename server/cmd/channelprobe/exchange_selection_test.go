package main

import (
	"encoding/binary"
	"testing"

	"dnflocal/internal/characters"
)

func TestShopSelectorsCN(t *testing.T) {
	src := testSelectionSource(t)
	testItemLifetimeMode(t, true)
	ctx := t.Context()
	// Exercise both nested grants, including the sparse profession table.
	// None of the test roles are given the NPC's exchange currency.
	request := func(slot uint16, cat, sub byte, choice uint32) []byte {
		b := make([]byte, 16)
		binary.LittleEndian.PutUint16(b, slot)
		b[2], b[6], b[7] = 1, cat, sub
		binary.LittleEndian.PutUint32(b[8:], choice)
		return b
	}
	open := func(store *characters.Store, id int64, level byte, box uint32, p []byte) (characters.BoosterGranted, error) {
		used, rows, err := openSingleSelection(store, characters.Role{ID: id, Level: level}, box, p, src.index, src.tickets, src.equipment)
		if err != nil {
			return characters.BoosterGranted{}, err
		}
		if used.Quantity != 0 || len(rows) != 1 || rows[0].Count != 1 || rows[0].Template != binary.LittleEndian.Uint32(p[8:]) {
			t.Fatalf("unexpected %d grant: %+v, %+v", box, used, rows)
		}
		return rows[0], nil
	}
	for _, sub := range []uint32{10327013, 10327014, 10327015, 10327018} {
		store, id, slot := ceraPackageBuyer(t, characters.AbyssScaleBox)
		p := request(slot, 0, 0, sub)
		if _, err := open(store, id, 94, characters.AbyssScaleBox, p); err == nil {
			t.Fatal("ignored level requirement")
		}
		if _, err := open(store, id, 115, characters.AbyssScaleBox, request(slot, 0, 0, 10327016)); err == nil {
			t.Fatal("unlisted box accepted")
		}
		box, err := open(store, id, 115, characters.AbyssScaleBox, p)
		if err != nil || box.Slot < 65 || box.Slot > 120 {
			t.Fatalf("child %d %+v %v", sub, box, err)
		}
		if _, err = open(store, id, 115, characters.AbyssScaleBox, p); err == nil {
			t.Fatal("opened consumed box")
		}
		plan, err := src.load(ctx, sub, 115)
		if err != nil || len(plan.groups) != 67 {
			t.Fatalf("child %d: %v, groups=%d", sub, err, len(plan.groups))
		}
		for i, g := range plan.groups {
			for j := range g.Rows {
				r, e := src.reward(ctx, sub, plan, i, j)
				if e != nil || r.Stackable || r.Count != 1 {
					t.Fatalf("child %d, group %d/%d reward %v: %v", sub, g.Category, g.Subcategory, g.Rows[j], e)
				}
			}
		}
		last := plan.groups[len(plan.groups)-1]
		pick := uint32(last.Rows[len(last.Rows)-1][0])
		if _, err = open(store, id, 115, sub, request(box.Slot, 0, 0, pick)); err == nil {
			t.Fatal("cross-job choice accepted")
		}
		reward, err := open(store, id, 115, sub, request(box.Slot, last.Category, last.Subcategory, pick))
		if err != nil || reward.Slot < 9 || reward.Slot > 64 {
			t.Fatalf("equipment %d: %+v %v", pick, reward, err)
		}
		items, err := store.Items(ctx, id)
		if err != nil || len(items) != 1 || items[0].Template != pick || items[0].ID == 0 {
			t.Fatalf("missing equipment %v %v", items, err)
		}
	}
	for _, pair := range [][3]uint32{{fateOrbSelection, 490718491, 490719877}, {fateOrbSelectionSummer, 490719877, 490718491}} {
		for orb := pair[1]; orb < pair[1]+5; orb++ {
			store, id, slot := ceraPackageBuyer(t, pair[0])
			for _, bad := range [][]byte{request(slot, 0, 0, pair[2]), request(slot, 0, 1, orb), request(slot, 0, 0, pair[0])} {
				if _, err := open(store, id, 115, pair[0], bad); err == nil {
					t.Fatal("invalid orb accepted")
				}
			}
			p := request(slot, 0, 0, orb)
			got, err := open(store, id, 115, pair[0], p)
			if err != nil || got.Slot < 65 || got.Slot > 120 {
				t.Fatalf("orb %d: %+v %v", orb, got, err)
			}
			if _, err = open(store, id, 115, pair[0], p); err == nil {
				t.Fatal("duplicated orb")
			}
			items, err := store.Items(ctx, id)
			if err != nil || len(items) != 1 || items[0].Template != orb || items[0].Quantity != 1 {
				t.Fatalf("missing orb %v %v", items, err)
			}
		}
	}
}
