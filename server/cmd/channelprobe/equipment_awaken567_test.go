package main

import (
	"bytes"
	"database/sql"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestEquipmentAwaken567ActualShared(t *testing.T) {
	dir := os.Getenv("DNF_TEST_567_BASE")
	save := os.Getenv("DNF_TEST_MIGRATED_SAVE")
	if dir == "" || save == "" {
		t.Skip("actual PVF and migration fixture")
	}
	ck := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	ctx := t.Context()
	archive, e := pvf.OpenScriptCache(filepath.Join(dir, "scripts-conquest.db"))
	ck(e)
	defer archive.Close()
	eq, e := catalog.NewPVFEquipmentLookup(archive)
	ck(e)
	tickets, e := catalog.ImportUpgradeTicketCatalog(archive)
	ck(e)
	rules, e := catalog.LoadEquipmentAwaken567()
	ck(e)
	q, e := rules.Quote(100201089, 0, 1)
	ck(e)
	if q.Cost[0] != 600000 || q.Cost[10361514] != 20 {
		t.Fatal("current source cost mismatch")
	}
	if _, e = rules.Quote(101040834, 3, 1); e == nil {
		t.Fatal("actual terminal equipment allowed further awakening")
	}
	path := filepath.Join(t.TempDir(), "awake.sqlite")
	in, e := os.Open(save)
	ck(e)
	out, e := os.Create(path)
	ck(e)
	_, e = io.Copy(out, in)
	ck(e)
	ck(in.Close())
	ck(out.Close())
	// Isolated bag fixture for final promotion's known extra PVF material.
	// Shared materials themselves come from the real authorized account ledger
	// migration API; never edit an old retention table directly.
	raw, e := sql.Open("sqlite", path)
	ck(e)
	var slot uint16
	for j := uint16(100); j < 176; j++ {
		var n int
		ck(raw.QueryRow("SELECT (SELECT count(*) FROM items WHERE character_id=1 AND space=0 AND slot=?)+(SELECT count(*) FROM stackable_items WHERE character_id=1 AND slot=?)", j, j).Scan(&n))
		if n == 0 {
			slot = j
			break
		}
	}
	if slot == 0 {
		t.Fatal("no test bag slot")
	}
	_, e = raw.Exec("INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(1,?,10400396,165)", slot)
	ck(e)
	ck(raw.Close())
	db, e := characters.Open(path)
	ck(e)
	defer db.Close()
	ck(db.RestoreSharedMaterials(ctx, 1, tickets.StackableDef))
	roles, e := db.List(ctx)
	ck(e)
	r := roles[0]
	list, e := db.Items(ctx, 1)
	ck(e)
	item, ok := findSlotItem(list, 0, 9)
	if !ok || item.Template != 100201089 || len(item.State) != 212 || item.State[197] != 0 {
		t.Fatal("actual legendary fixture")
	}
	originalGold, e := db.Gold(ctx, 1)
	ck(e)
	balance := func(role int64, template uint32) uint32 {
		rows, _, e := db.SharedMaterialRows(ctx, role)
		ck(e)
		for _, row := range rows {
			if row.Template == template {
				return row.Quantity
			}
		}
		t.Fatal("missing shared material")
		return 0
	}
	before := balance(1, 10361514)
	beforeEpic := balance(1, 10361515)
	if before != 10000000 || beforeEpic != 9999992 {
		t.Fatal("actual migrated account ledger wrong")
	}
	req := make([]byte, 16)
	binary.LittleEndian.PutUint32(req[2:], 1)
	binary.LittleEndian.PutUint16(req[7:], 9)
	binary.LittleEndian.PutUint32(req[9:], 100201089)
	for i := 0; i < 3; i++ {
		res, e := processAwaken567(ctx, db, r, eq, rules, req, uint16(310+i), "fixture")
		ck(e)
		if res.Response[0] != 1 || res.Replayed {
			t.Fatal("awakening receipt")
		}
	}
	replay, e := processAwaken567(ctx, db, r, eq, rules, req, 312, "fixture")
	ck(e)
	if !replay.Replayed {
		t.Fatal("awakening replay")
	}
	if before-balance(1, 10361514) != 60 || balance(2, 10361514) != balance(1, 10361514) {
		t.Fatal("shared material not exact or split account")
	}
	list, e = db.Items(ctx, 1)
	ck(e)
	leveled, ok := findSlotItem(list, 0, 9)
	if !ok || leveled.ID != item.ID || leveled.State[197] != 3 {
		t.Fatal("missing awakened equipment")
	}
	expected := bytes.Clone(item.State)
	expected[197] = 3
	if !bytes.Equal(expected, leveled.State) {
		t.Fatal("awakening mutated unrelated state")
	}
	binary.LittleEndian.PutUint32(req[9:], 100201090)
	res, e := processAwaken567(ctx, db, r, eq, rules, req, 313, "fixture")
	ck(e)
	if res.Response[0] != 1 {
		t.Fatal("promotion")
	}
	ck(db.Close())
	db, e = characters.Open(path)
	ck(e)
	defer db.Close()
	list, e = db.Items(ctx, 1)
	ck(e)
	promoted, ok := findSlotItem(list, 0, 9)
	if !ok || promoted.ID != item.ID || promoted.Template != 100201090 {
		t.Fatal("promotion template lost")
	}
	expected = bytes.Clone(item.State)
	binary.LittleEndian.PutUint32(expected[2:6], 100201090)
	expected[197] = 0
	expected[123] &= 0xcf
	if !bytes.Equal(expected, promoted.State) {
		t.Fatal("promotion changed unlisted fields")
	}
	if beforeEpic-balance(1, 10361515) != 20 {
		t.Fatal("promotion material")
	}
	if _, ok = findSlotItem(list, 0, slot); ok {
		t.Fatal("promotion bag material unpaid")
	}
	gold, e := db.Gold(ctx, 1)
	ck(e)
	if originalGold-gold != 6100000 {
		t.Fatalf("gold %d expected 6100000", originalGold-gold)
	}
}
