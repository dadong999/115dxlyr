package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
)

func TestCreatureEnchantCNSession(t *testing.T) {
	dir, path := os.Getenv("DNF_TEST_CATALOG_DIR"), os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if dir == "" || path == "" {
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
	eq, err := catalog.NewPVFEquipmentLookup(a)
	check(err)
	old := itemByTemplate
	itemByTemplate = eq.Item
	defer func() { itemByTemplate = old }()
	ordinary, err := catalog.ImportOrdinaryEnchant(a, eq)
	check(err)
	starter, err := catalog.LoadStarter(filepath.Join(dir, "starter.json"), a.Snapshot().Checksum)
	check(err)
	const nymph, other = 400991307, 400991371
	for _, start := range []uint32{490718491, 490719877} {
		for n := range uint32(5) {
			card, err := ordinary.Roll(start+n, nymph, 0, 0, 1, 115, "[swordman]")
			if err != nil || card != 490718647+n || ordinary.CardFame(card, 0) == 0 {
				t.Fatalf("bead %d, card %d, %v", start+n, card, err)
			}
		}
	}
	ctx := t.Context()
	db, err := characters.Open(":memory:")
	check(err)
	defer db.Close()
	check(db.OpenGameplay(ctx))
	role, err := db.Create(ctx, "TestPet", 0, make([]byte, 12))
	check(err)
	role.Level = 115
	box, err := db.GrantBagItem(ctx, role.ID, "pets", 490719591, 1, 1, "[booster]")
	check(err)
	_, _, err = db.UseBooster(ctx, characters.BoosterUse{Role: role.ID, Slot: box.Slot, Template: box.Template, Origin: "test", Rewards: []characters.BoosterReward{
		{Template: nymph, Count: 1, CreatureKind: "[creature]"},
		{Template: other, Count: 1, CreatureKind: "[creature]"},
	}})
	check(err)
	session := make(titleEnchantSession)
	now := time.Unix(101, 0)
	apply := func(bead characters.Item, space byte, slot uint16, want uint32, replay bool) {
		t.Helper()
		p := make([]byte, 16)
		binary.LittleEndian.PutUint16(p[1:], bead.Slot)
		p[3] = space
		binary.LittleEndian.PutUint16(p[4:], slot)
		req, reply, again, err := session.apply(db, nil, ordinary, starter, role, "test", 6, p, now, true)
		items, readErr := db.Items(ctx, role.ID)
		check(readErr)
		_, found := findSlotItem(items, 0, bead.Slot)
		if want == 0 {
			if err == nil || again || reply[0] != 0 || !found {
				t.Fatal("incompatible target", err, again, found)
			}
			return
		}
		check(err)
		if again != replay || found || !bytes.Equal(reply, gamewire.OrdinaryEnchantSuccess(req)) {
			t.Fatal("unexpected receipt", reply, again, found)
		}
		out := titleSlotUpdates(req, items)
		empty := gamewire.EmptyItemRecord(bead.Slot)
		if len(out) != 2 || out[0].ID != 14 || out[0].Body[0] != space ||
			binary.LittleEndian.Uint32(out[0].Body[3+6:]) == 0 ||
			binary.LittleEndian.Uint32(out[0].Body[3+14:]) != want ||
			!bytes.Equal(out[1].Body[3:], empty[:]) {
			t.Fatal("missing pet key, card or bead removal")
		}
		if space == 3 {
			pet, ok := findSlotItem(items, space, slot)
			if !ok {
				t.Fatal("missing worn pet")
			}
			_, err = gamewire.EquipmentDetailSection([]gamewire.SpaceRow{{Record: gamewire.StoredItemRecord(pet), CreatureLevel: gamewire.CreatureLevel(pet)}})
			check(err)
		}
	}
	fire, err := db.GrantBagItem(ctx, role.ID, "fire", 490718491, 1, 1, "[enchant waste]")
	check(err)
	apply(fire, 7, 1, 0, false)
	apply(fire, 7, 0, 490718647, false)
	apply(fire, 7, 0, 490718647, true)
	check(db.MoveCreature(ctx, role.ID, characters.BagMove{FromSpace: 7, FromID: nymph, ToSpace: 3, ToSlot: 26}, eq.Item))
	all, err := db.GrantBagItem(ctx, role.ID, "all", 490718495, 1, 1, "[enchant waste]")
	check(err)
	apply(all, 3, 26, 490718651, false)
}
