package main

import (
	"bytes"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
	"dnflocal/internal/world"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTownTeleportNativeVisual567(t *testing.T) {
	for _, tc := range []struct {
		depart bool
		hex    string
	}{{true, "040101004c0d03000000000000000000"}, {false, "050101004c0d03000000000000000000"}} {
		want, _ := hex.DecodeString(tc.hex)
		p := townTeleportEffect567(1, 200012, tc.depart)
		if p.ID != 365 || p.Kind != 0 || !bytes.Equal(p.Body, want) {
			t.Fatal(p)
		}
	}
	if !bytes.Equal(townTeleportCooldown567(300).Body, []byte{1, 3, 44, 1, 0, 0, 0, 0}) {
		t.Fatal("cooldown")
	}
}

func TestTownTeleportVisualActual567(t *testing.T) {
	path, backup := os.Getenv("DECORATION_SKIN_PVF"), os.Getenv("DECORATION_SKIN_BACKUP")
	if path == "" || backup == "" {
		t.Skip("actual PVF and isolated save")
	}
	a, e := pvf.OpenScriptCache(path)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	cat, e := catalog.NewPVFDecorationSkinCatalog567(a)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(backup)
	if e != nil {
		t.Fatal(e)
	}
	db := filepath.Join(t.TempDir(), "copy.sqlite")
	if e = os.WriteFile(db, raw, 0600); e != nil {
		t.Fatal(e)
	}
	store, e := characters.Open(db)
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	ctx := t.Context()
	role := characters.Role{ID: 1, Level: 115}
	town := &world.Session{Role: role, Position: characters.Position{Town: 38, Area: 1, X: 544, Y: 311}}
	var v townTeleportVisual567
	now := time.Now()
	state, e := store.DecorationSkins567(ctx, 1, 8, cat)
	if e != nil {
		t.Fatal(e)
	}
	if state.Selected != 200012 || len(state.Character)+len(state.Account) != 15 {
		t.Fatal(state)
	}
	pp, e := v.depart(store, cat, 1, town, nil, true, now)
	if e != nil || len(pp) != 2 || pp[0].ID != 2262 || !bytes.Equal(pp[1].Body, townTeleportEffect567(1, 200012, true).Body) {
		t.Fatal(pp, e)
	}
	pp, e = v.depart(store, cat, 1, town, nil, true, now)
	if e != nil || len(pp) != 1 || pp[0].ID != 2262 {
		t.Fatal("duplicate", pp, e)
	}
	if _, e = v.depart(store, cat, 2, town, nil, true, now); e == nil {
		t.Fatal("wrong actor")
	}
	if _, e = v.depart(store, cat, 1, town, []byte{1}, true, now); e == nil {
		t.Fatal("bad body")
	}
	// Stage87 actual C36 #126 from Seria to the target, marker5.
	req, _ := hex.DecodeString("f100000001000000060148010526000000010000000000000500000000000000")
	town.Position = characters.Position{Town: 241, Area: 1, X: 262, Y: 328}
	packets := append([]world.Packet{{Name: "town_change_ack", Kind: 1, ID: 36, Body: []byte{1}}}, town.Placement()...)
	pp, e = v.arrive(store, cat, 1, town, 38, 1, req, packets)
	if e != nil || len(pp) != 1 || !bytes.Equal(pp[0].Body, townTeleportEffect567(1, 200012, false).Body) {
		t.Fatal(pp, e)
	}
	// Same-area duplicate cannot replay. Ordinary C36 (actual #157) no effect.
	pp, e = v.arrive(store, cat, 1, town, 241, 1, req, packets)
	if e != nil || len(pp) != 0 {
		t.Fatal("duplicate", pp, e)
	}
	ordinary, _ := hex.DecodeString("f1000000000000006600dc0005f1000000010000000000000000000000000000")
	town.Position = characters.Position{Town: 241, Area: 0, X: 102, Y: 220}
	pp, e = v.arrive(store, cat, 1, town, 241, 1, ordinary, packets)
	if e != nil || len(pp) != 0 {
		t.Fatal("ordinary", pp, e)
	}
	// Non-ACK C36 or wrong role is never projected.
	town.Position = characters.Position{Town: 241, Area: 1, X: 262, Y: 328}
	for _, pkg := range [][]world.Packet{nil, packets[1:], packets[:2]} {
		pp, e = v.arrive(store, cat, 1, town, 38, 1, req, pkg)
		if e != nil || len(pp) != 0 {
			t.Fatal("failed move", pp, e)
		}
	}
	pp, e = v.arrive(store, cat, 2, town, 38, 1, req, packets)
	if e != nil || len(pp) != 0 {
		t.Fatal("foreign actor", pp, e)
	}
	// All actual owned airship skins (not numeric ranges or invented grants).
	for _, list := range [][]uint32{state.Character, state.Account} {
		for _, id := range list {
			sel, e := store.SelectDecorationSkin567(ctx, 1, 8, id, cat)
			if e != nil || sel.Selected != id {
				t.Fatal(id, e)
			}
			got, e := selectedTownTeleportSkin567(store, 1, cat)
			if e != nil || got != id {
				t.Fatal(id, got, e)
			}
			pp, e = v.arrive(store, cat, 1, town, 38, 1, req, packets)
			if e != nil || len(pp) != 1 || !bytes.Equal(pp[0].Body, townTeleportEffect567(1, id, false).Body) {
				t.Fatal(id, pp, e)
			}
		}
	}
	// The second character has its own authored default; do not borrow role1.
	got, e := selectedTownTeleportSkin567(store, 2, cat)
	if e != nil || got != cat.Defaults[8] {
		t.Fatal(got, e)
	}
}
