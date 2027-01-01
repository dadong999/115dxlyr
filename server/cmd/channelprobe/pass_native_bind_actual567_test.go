package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

func TestCharacterPassNativeActual567(t *testing.T) {
	src := os.Getenv("DNF_TEST_PASS_SAVE")
	cache := os.Getenv("DNF_TEST_567_CACHE")
	script := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if src == "" || cache == "" || script == "" {
		t.Skip("requires copied CN567 migrated role DB and PVF cache")
	}
	ctx := context.Background()
	open := func(name string) *pvf.Archive {
		a, e := pvf.OpenScriptCache(name)
		if e != nil {
			t.Fatal(e)
		}
		a.SetPermanentItems(true)
		t.Cleanup(func() { a.Close() })
		return a
	}
	defs, e := catalog.LoadCharacterPasses567(open(cache))
	if e != nil {
		t.Fatal(e)
	}
	tickets, e := catalog.ImportUpgradeTicketCatalog(open(script))
	if e != nil {
		t.Fatal(e)
	}
	plans := map[uint32]*characters.PassPlan567{}
	for id, d := range defs {
		p, e := characters.NewPassPlan567(d, tickets)
		if e != nil {
			t.Fatal(e)
		}
		plans[id] = p
	}
	raw, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	dst := filepath.Join(t.TempDir(), "copy.sqlite")
	if e = os.WriteFile(dst, raw, 0600); e != nil {
		t.Fatal(e)
	}
	store, e := characters.Open(dst)
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	roles, e := store.List(ctx)
	if e != nil || len(roles) != 71 {
		t.Fatal(len(roles), e)
	}
	for _, p := range plans {
		ok, e := store.CharacterPassUnbound567(ctx, "local-stage1", p.ID)
		if e != nil || !ok {
			t.Fatal("unexpected prior pass state", p.ID, ok, e)
		}
	}
	body, e := hex.DecodeString("22030000010000004400000000000000")
	if e != nil {
		t.Fatal(e)
	}
	var op []uint16
	send := func(k byte, id uint16, b []byte) error {
		op = append(op, id)
		if id == 2096 && (k != 0 || len(b) != 1978 || binary.LittleEndian.Uint32(b[23:]) != 68) {
			t.Fatalf("bound profile %d %d", k, len(b))
		}
		if id == 681 && (k != 1 || len(b) != 48 || b[0] != 1) {
			t.Fatal("not success ack")
		}
		return nil
	}
	for i := 0; i < 2; i++ {
		op = nil
		handled, e := handleNativePassBind567(store, plans, body, true, send, nil)
		if e != nil || !handled || len(op) != 2 || op[0] != 2096 || op[1] != 681 {
			t.Fatal(op, handled, e)
		}
	}
	st, slot, e := store.NativePassProfile567(ctx, plans[802])
	if e != nil || st != (characters.PassState567{Role: 69}) || slot != 68 {
		t.Fatal(st, slot, e)
	}
	independent, e := store.CharacterPassUnbound567(ctx, "local-stage1", 2698)
	if e != nil || !independent {
		t.Fatal("other activity changed", independent, e)
	}
}
