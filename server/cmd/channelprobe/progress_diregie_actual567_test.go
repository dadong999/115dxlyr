package main

import (
	"bytes"
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDiregieActualC2364AllRoles567(t *testing.T) {
	cache := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if cache == "" {
		t.Skip("actual PVF cache required")
	}
	ck := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	a, e := pvf.OpenScriptCache(cache)
	ck(e)
	defer a.Close()
	c, e := loadProgress567(a.Snapshot().Checksum)
	ck(e)
	eq, e := catalog.NewPVFEquipmentLookup(a)
	ck(e)
	tickets, e := catalog.ImportUpgradeTicketCatalog(a)
	ck(e)
	g := c.Tables["diregie"].Groups[1]
	if g.Upgrades[101040834] != 101040852 || g.Materials[10361516] != 2 || g.Materials[10413522] != 80 || g.Gold != 500000 {
		t.Fatal("current PVF mismatch", g)
	}
	path := filepath.Join(t.TempDir(), "progress.db")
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
		items[i] = wearArmoryTest(t, s, roles[i].ID, 12, 101040834)
		raw := make([]byte, 212)
		binary.LittleEndian.PutUint16(raw, 12)
		binary.LittleEndian.PutUint32(raw[2:], 101040834)
		binary.LittleEndian.PutUint32(raw[6:], 999999998)
		raw[10] = 0x13
		binary.LittleEndian.PutUint16(raw[11:], items[i].Durability)
		binary.LittleEndian.PutUint32(raw[14:], 490053496)
		raw[19] = 3
		raw[20] = 8
		raw[197] = 3
		binary.LittleEndian.PutUint32(raw[208:], 490043407)
		states[i] = raw
		_, e = s.CollectGold(ctx, roles[i].ID, fmt.Sprintf("wallet:%d", i), 1000000)
		ck(e)
		if i != 1 {
			_, e = s.CollectStackableCount(ctx, roles[i].ID, fmt.Sprintf("bag:%d", i), 10413522, 160, 9999, [2]uint16{121, 184})
			ck(e)
		}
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
		ck(s.RestoreSharedMaterials(ctx, r.ID, tickets.StackableDef))
	}
	_, e = s.GrantBagItem(ctx, roles[0].ID, "shared", 10361516, 4, 999, "[material]")
	ck(e)
	balance := func(r characters.Role) uint32 {
		rows, _, e := s.SharedMaterialRows(ctx, r.ID)
		ck(e)
		for _, x := range rows {
			if x.Template == 10361516 {
				return x.Quantity
			}
		}
		t.Fatal("missing native shared material")
		return 0
	}
	body, e := hex.DecodeString("00000000030000000c00000001000000")
	ck(e)
	verify := func(i int, after bool) {
		rows, e := s.Items(ctx, roles[i].ID)
		ck(e)
		row, ok := findSlotItem(rows, 3, 12)
		expected := append([]byte(nil), states[i]...)
		if after {
			binary.LittleEndian.PutUint32(expected[2:], 101040852)
			expected[197] = 0
		}
		if !ok || row.ID != items[i].ID || !bytes.Equal(row.State, expected) {
			t.Fatalf("state mismatch role %d got %x want %x", i, row.State, expected)
		}
	}
	if balance(roles[0]) != 4 || balance(roles[1]) != 4 || balance(roles[2]) != 0 {
		t.Fatal("native balances")
	}
	// A different account cannot debit A. Missing bag material must roll back the
	// native debit and gold even though the account has enough currency.
	for _, i := range []int{2, 1} {
		if _, e = c.apply(ctx, s, roles[i], "fail", 2364, body, eq, false); e == nil {
			t.Fatal("illegal success", i)
		}
		verify(i, false)
		gold, e := s.Gold(ctx, roles[i].ID)
		ck(e)
		if gold != 1000000 {
			t.Fatal("failed payment changed gold")
		}
	}
	if balance(roles[0]) != 4 {
		t.Fatal("failed transaction consumed shared currency")
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			_, e = s.CollectStackableCount(ctx, roles[i].ID, fmt.Sprintf("bag:%d", i), 10413522, 160, 9999, [2]uint16{121, 184})
			ck(e)
		}
		out, e := c.apply(ctx, s, roles[i], "actual", 2364, body, eq, false)
		ck(e)
		if out.Before != 101040834 || out.After != 101040852 || out.Response[0] != 1 {
			t.Fatal(out)
		}
		verify(i, true)
		if again, e := c.apply(ctx, s, roles[i], "actual", 2364, body, eq, false); e != nil || !again.Replayed {
			t.Fatal(again, e)
		}
		if _, e = c.apply(ctx, s, roles[i], "new", 2364, body, eq, false); e == nil {
			t.Fatal("repeat upgrade accepted")
		}
		gold, e := s.Gold(ctx, roles[i].ID)
		ck(e)
		if gold != 500000 {
			t.Fatal(gold)
		}
		var bag uint32
		rows, e := s.Items(ctx, roles[i].ID)
		ck(e)
		for _, x := range rows {
			if x.Template == 10413522 {
				bag += x.Quantity
			}
		}
		if bag != 80 || balance(roles[0]) != uint32(2-2*i) || balance(roles[2]) != 0 {
			t.Fatal("incorrect payment", bag)
		}
	}
}
