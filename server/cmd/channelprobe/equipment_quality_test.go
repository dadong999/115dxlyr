package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
)

func TestMasterEquipmentQuality81CN567(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		t.Skip("requires current CN catalog")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a, err := pvf.OpenScriptCache(path)
	check(err)
	defer a.Close()
	a.SetPermanentItems(true)
	tickets, err := catalog.ImportUpgradeTicketCatalog(a)
	check(err)

	gear, err := catalog.NewPVFEquipmentLookup(a)
	check(err)
	testItemLifetimeMode(t, true)
	requireMaster := func(box, target uint32) error {
		t.Helper()
		script, e := tickets.StackableScript(box)
		check(e)
		rule, e := catalog.ParseKaleido567(box, script)
		if e != nil {
			return e
		}
		def, ok := gear.Item(target)
		if !ok {
			t.Fatalf("missing target %d", target)
		}
		return rule.RequireTarget(def, "[swordman]", 115)
	}
	for _, box := range []uint32{490025325, 10150863, 490031481, 490036772} {
		for _, id := range []uint32{101011322, 101001152, 101001075} {
			err = requireMaster(box, id)
			if err != nil {
				t.Fatal(box, id, err)
			}
		}
		for _, id := range []uint32{26001, 100050897} {
			if err := requireMaster(box, id); err == nil {
				t.Fatal("accepted title or mythology", id)
			}
		}
	}
	if err := requireMaster(10150863, 101001151); err == nil {
		t.Fatal("old epic-only box accepted 115 legendary")
	}
	if err := requireMaster(490025325, 101001151); err != nil {
		t.Fatal("lost existing legendary eligibility", err)
	}
	if err := requireMaster(10305817, 101011322); err == nil {
		t.Fatal("consumed outer booster as a box")
	}
	le := binary.LittleEndian
	t.Run("retain quality after reinforcement", func(t *testing.T) {
		old := seedEquipmentState(9, 100100171, 50, 0, 0, 0)
		le.PutUint32(old[6:], catalog.MaxSuperiorQualitySeed567)
		store := openUpgradeTicketTestStore(t,
			upgradeTicketTestSeed{"INSERT INTO items(character_id,space,slot,template,durability,origin) VALUES(2,0,13,100100171,50,'test:quality80')", nil},
			upgradeTicketTestSeed{"INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(2,68,7851,1)", nil},
			upgradeTicketTestSeed{"INSERT INTO item_growth SELECT id,character_id,?,'before' FROM items WHERE character_id=2 AND origin='test:quality80'", []any{old}},
		)
		b := buildUpgradeTicketPlain(0, 0, 13, 100100171, 68, -1, 0, 0)
		out := processUpgradeTicket80(t.Context(), store, tickets, 2, 85, "[fighter]", b, 7, upgradeTicketTestNow(), func(int) (int, error) { return 0, nil })
		items, err := store.Items(t.Context(), 2)
		gear, ok := findSlotItem(items, 0, 13)
		if err != nil || !out.Committed || !ok || len(gear.State) != 212 || gear.State[10] != 1 || le.Uint32(gear.State[6:]) != catalog.MaxSuperiorQualitySeed567 {
			t.Fatal("reinforcement lost grade", err, out.Err, gear.State)
		}
	})
	for _, worn := range []bool{false, true} {
		space, slot, source, n := byte(0), uint16(16), uint32(490025325), uint32(1)
		if worn {
			space, slot, source, n = 3, 12, 10150863, 2
		}
		old := seedEquipmentState(9, 101011322, 48, 12, 2, 45)
		old[87], old[119] = 8, 128
		le.PutUint32(old[14:], 490712396)
		le.PutUint32(old[6:], 29296)
		store := openUpgradeTicketTestStore(t,
			upgradeTicketTestSeed{"INSERT INTO characters(id,account,slot,name,name_key,profession,options,level,created_at,source_sha256) VALUES(2,'local-stage1',0,'Master','master',0,zeroblob(12),115,'test','test')", nil},
			upgradeTicketTestSeed{"INSERT INTO items(character_id,space,slot,template,durability,origin) VALUES(2,?,?,101011322,48,'test:quality')", []any{space, slot}},
			upgradeTicketTestSeed{"INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(2,120,?,?)", []any{source, n}},
			upgradeTicketTestSeed{"INSERT INTO item_growth SELECT id,character_id,?,'before' FROM items WHERE character_id=2 AND origin='test:quality'", []any{old}},
		)
		// 56.7.15 C81, target 101011322 in slot 16 and box slot 120.
		request := []byte{16, 0, 122, 79, 5, 6, 0, 120, 0, 0, 0, 0, 0, 0, 0, 0}
		if worn {
			request[0], request[6] = 12, 3
			le.PutUint32(request[11:], source)
		}

		role := characters.Role{ID: 2, Level: 115}
		apply := func(b []byte, seq uint16, town bool) ([]entryPacket, error) {
			return processEquipmentQuality567(t.Context(), store, role, gear, tickets, b, seq, town)
		}
		bad := bytes.Clone(request)
		bad[2]++
		if _, e := apply(bad, 1, true); e == nil {
			t.Fatal("wrong item accepted")
		}
		if _, e := apply(request, 2, false); e == nil {
			t.Fatal("used in dungeon")
		}
		packets, err := apply(request, 3, true)
		check(err)
		want := bytes.Clone(old)
		le.PutUint16(want, slot)
		le.PutUint32(want[6:], catalog.MaxSuperiorQualitySeed567)
		last := packets[len(packets)-1]
		if last.Kind != 1 || last.ID != 81 || !bytes.Equal(last.Body, gamewire.EquipmentQualitySuccess81(120, n-1)) || packets[0].ID != 14 || packets[0].Body[0] != space || !bytes.Equal(packets[0].Body[3:215], want) {
			t.Fatal("wrong grade or response")
		}
		_, err = apply(request, 3, true)
		check(err)
		if worn {
			if _, e := apply(request, 4, true); e != errAlreadySuperior567 {
				t.Fatalf("second use at 100%%: %v", e)
			}
		}
		items, err := store.Items(t.Context(), role.ID)
		check(err)
		target, ok := findSlotItem(items, space, slot)
		if !ok || !bytes.Equal(target.State, want) {
			t.Fatal("missing quality or lost equipment data")
		}
		box, ok := findSlotItem(items, 0, 120)
		if ok != (n > 1) || box.Quantity != n-1 {
			t.Fatal("wrong box count", box.Quantity)
		}
	}
}
