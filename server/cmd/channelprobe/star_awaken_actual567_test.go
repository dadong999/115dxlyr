package main

import (
	"bytes"
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"testing"
)

func TestStarAwakenActualAccountInventory567(t *testing.T) {
	configureOathFameTest567(t)
	ck := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	eq := oathSet567.gear
	rules, e := catalog.LoadEquipmentAwaken567()
	ck(e)
	for lev := byte(0); lev < 3; lev++ {
		q, e := rules.Quote(100401606, lev, 1)
		ck(e)
		if q.Cost[0] != 800000 || q.Cost[catalog.RadiantSoul567] != 100 {
			t.Fatal("actual source price mismatch", q)
		}
	}
	if _, e = rules.Quote(100401606, 3, 1); e == nil {
		t.Fatal("unexpected fourth authored stage")
	}
	path := filepath.Join(t.TempDir(), "star.db")
	s, e := characters.Open(path, characters.Policy{InitialFatigue: 156})
	ck(e)
	defer s.Close()
	ctx := t.Context()
	for _, open := range []func(context.Context) error{s.OpenGameplay, s.OpenQuestsAndWallets, s.OpenMail, s.OpenAdmin} {
		ck(open(ctx))
	}
	roles := make([]characters.Role, 3)
	items := make([]characters.Item, 3)
	states := make([][]byte, 3)
	for i := range roles {
		roles[i], e = s.Create(ctx, fmt.Sprintf("Fixture%d", i), 0, make([]byte, 12))
		ck(e)
		roles[i].Level = 115
		items[i] = wearArmoryTest(t, s, roles[i].ID, 41, 100401606)
		raw := make([]byte, 212)
		binary.LittleEndian.PutUint16(raw, 37)
		binary.LittleEndian.PutUint32(raw[2:], 100401606)
		binary.LittleEndian.PutUint32(raw[6:], 999999995)
		binary.LittleEndian.PutUint16(raw[11:], items[i].Durability)
		raw[123] = 0x10
		raw[96] = 1 // native journal/sort lock remains untouched
		states[i] = raw
		_, e = s.CollectGold(ctx, roles[i].ID, fmt.Sprintf("gold:%d", i), 3000000)
		ck(e)
	}
	ck(s.Close())
	db, e := sql.Open("sqlite", path)
	ck(e)
	for i, r := range roles {
		account := "account-A"
		if i == 2 {
			account = "account-B"
		}
		_, e = db.Exec("UPDATE characters SET account=? WHERE id=?", account, r.ID)
		ck(e)
		_, e = db.Exec("INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,'fixture') ON CONFLICT(item_id) DO UPDATE SET state=excluded.state", items[i].ID, r.ID, states[i])
		ck(e)
	}
	ck(db.Close())
	s, e = characters.Open(path)
	ck(e)
	defer s.Close()
	for _, r := range roles {
		ck(s.PrepareEventAccountInventory567(ctx, r.ID))
	}
	// Exact real count in space44 from a fresh synthetic fixture; no formal save is used.
	_, e = s.GrantBagItem(ctx, roles[0].ID, "native-radiant", catalog.RadiantSoul567, 352600, 999999999, "[material]")
	ck(e)
	// Verify native-ledger routing, no ordinary bag shadow.
	count := func(i int) uint32 {
		list, _, e := s.EventAccountInventory567(ctx, roles[i].ID)
		ck(e)
		var count uint32
		for _, row := range list {
			if row.Template == catalog.RadiantSoul567 {
				count = row.Quantity
				if len(row.State) == 212 && binary.LittleEndian.Uint32(row.State[6:10]) != count {
					t.Fatal("stale raw count")
				}
			}
		}
		body, e := eventInventorySnapshot567(list)
		ck(e)
		if len(body) == 0 || body[0] != 44 {
			t.Fatal("missing native event inventory space")
		}
		return count
	}
	if count(0) != 352600 || count(1) != 352600 || count(2) != 0 {
		t.Fatal("native source not shared correctly", count(0))
	}
	body, e := hex.DecodeString("c00001000000032900c601fc05000000")
	ck(e)
	verify := func(i int, lev byte) {
		list, e := s.Items(ctx, roles[i].ID)
		ck(e)
		row, ok := findSlotItem(list, 3, 41)
		expected := bytes.Clone(states[i])
		expected[197] = lev
		if !ok || row.ID != items[i].ID || !bytes.Equal(row.State, expected) {
			t.Fatalf("gear state mismatch %x want %x", row.State, expected)
		}
		if oathSetPoints567(list, 115) != uint32(165+10*int(lev)) {
			t.Fatal("incorrect oath points", oathSetPoints567(list, 115))
		}
	}
	// The other account owns an identical stone but has no materials: no gold or equipment mutation.
	if _, e = processAwaken567(ctx, s, roles[2], eq, rules, body, 1, "first"); e == nil {
		t.Fatal("foreign account used materials")
	}
	verify(2, 0)
	gold, e := s.Gold(ctx, roles[2].ID)
	ck(e)
	if gold != 3000000 {
		t.Fatal("unexpected failed gold debit")
	}
	left := uint32(352600)
	for i := 0; i < 2; i++ {
		verify(i, 0)
		for lev := byte(1); lev <= 3; lev++ {
			out, e := processAwaken567(ctx, s, roles[i], eq, rules, body, uint16(lev), "first")
			ck(e)
			if out.Response[0] != 1 {
				t.Fatal(out)
			}
			left -= 100
			verify(i, lev)
			again, e := processAwaken567(ctx, s, roles[i], eq, rules, body, uint16(lev), "first")
			ck(e)
			if !again.Replayed || count(0) != left || count(1) != left || count(2) != 0 {
				t.Fatal("duplicate/cross-account debit")
			}
		}
		if _, e = processAwaken567(ctx, s, roles[i], eq, rules, body, 4, "first"); e == nil {
			t.Fatal("terminal stone accepted")
		}
		gold, e := s.Gold(ctx, roles[i].ID)
		ck(e)
		if gold != 600000 {
			t.Fatal("gold count", gold)
		}
	}
	// Reset is a native C2259 operation with two -1 preview sentinels.
	// A previously used sequence must not cancel a new login's request.
	reset := bytes.Clone(body)
	reset[1] = 1
	binary.LittleEndian.PutUint32(reset[2:], 0xffffffff)
	binary.LittleEndian.PutUint32(reset[9:], 0xffffffff)
	if _, e = processAwaken567(ctx, s, roles[0], eq, rules, reset, 1, "first"); e == nil {
		t.Fatal("accepted a conflicting packet for the same receipt")
	}
	for _, replay := range []bool{false, true} {
		out, err := processAwaken567(ctx, s, roles[0], eq, rules, reset, 1, "second")
		ck(err)
		if out.Replayed != replay || count(0) != left+300 || count(1) != left+300 || count(2) != 0 {
			t.Fatal("reset refunded incorrectly", out, count(0))
		}
		verify(0, 0)
		verify(1, 3)
	}
	gold, e = s.Gold(ctx, roles[0].ID)
	ck(e)
	if gold != 600000 {
		t.Fatal("reset changed gold", gold)
	}
	_, e = s.CollectGold(ctx, roles[0].ID, "tune-after-reset", 200000)
	ck(e)
	out, e := processAwaken567(ctx, s, roles[0], eq, rules, body, 1, "third")
	ck(e)
	if out.Replayed || count(0) != left+200 {
		t.Fatal("new login reused first receipt", out)
	}
	verify(0, 1)
}
