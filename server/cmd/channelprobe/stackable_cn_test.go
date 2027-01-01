package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
	"dnflocal/internal/tutorial"
)

func TestGenericBoxScriptParsing(t *testing.T) {
	cache := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if cache == "" {
		t.Skip("DNF_TEST_SCRIPT_CACHE not set")
	}
	a, err := pvf.OpenScriptCache(cache)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	sc, err := catalog.ReadScript(a, "stackable/cash/chn_490711264.stk")
	if err != nil {
		t.Fatal(err)
	}
	groups, err := cnBoosterGroups(sc)
	if err != nil || len(groups) != 1 || groups[0].Entries[0].Template != 1 || groups[0].Entries[0].Weight != 1000 {
		t.Fatalf("490711264 groups=%+v err=%v", groups, err)
	}
	sc, err = catalog.ReadScript(a, "stackable/cash/chn_490720232.stk")
	if err != nil {
		t.Fatal(err)
	}
	groups, err = cnBoosterGroups(sc)
	if err != nil || len(groups) != 2 || groups[0].Entries[0].Template != 490720186 || groups[1].Entries[0].Template != 490720187 {
		t.Fatalf("490720232 groups=%+v err=%v", groups, err)
	}
	sc, err = catalog.ReadScript(a, "stackable/490043001/chn_490043204.stk")
	if err != nil {
		t.Fatal(err)
	}
	tab, err := cnParseSelectionTable(sc)
	if err != nil || tab.Count != 1 || len(tab.Categories[cnSelectionKey{0, 0}]) != 12 {
		t.Fatalf("490043204 table=%+v err=%v", tab, err)
	}
	// Synthetic selection payload: slot 5, amount 1, category 0/0, one item.
	reqBytes := make([]byte, 16)
	binary.LittleEndian.PutUint16(reqBytes, 5)
	binary.LittleEndian.PutUint32(reqBytes[2:], 1)
	reqBytes[6], reqBytes[7] = 0, 0
	binary.LittleEndian.PutUint32(reqBytes[8:], 100401597)
	req, err := cnParseSelectionRequest(reqBytes, tab)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := tab.Resolve(req)
	if err != nil || len(rows) != 1 || rows[0].Item != 100401597 || rows[0].Count != 1 {
		t.Fatalf("resolve rows=%+v err=%v", rows, err)
	}
}

func TestCubeContractSkillMaterialConsumption(t *testing.T) {
	ctx := context.Background()
	store, err := characters.Open(filepath.Join(t.TempDir(), "cube.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	role := &characters.Role{ID: 77}
	if err := store.EnableSharedMaterialsCN(ctx); err != nil {
		t.Fatal(err)
	}
	state, _ := json.Marshal(compatCubeState{Selection: 0, AtMs: 1, Material: 3033, Count: 2})
	if err := store.CompatWrite(ctx, role.ID, "cube.contract", state); err != nil {
		t.Fatal(err)
	}
	scene := &tutorial.Session{Store: store, Role: role.ID, Actor: uint16(role.ID), Active: true, Loaded: true, Normal: true}
	u := skillMaterialUse{}
	reply, _, useErr := u.apply(scene, role.ID, 1, characters.DiscardRequest{Reason: 3, Space: 0, Slot: 363, Template: 3033, Count: 2, Body: []byte{1}})
	if useErr == nil {
		t.Fatal("missing balance must reject")
	}
	if reply[0] != 0 {
		t.Fatalf("reply %x", reply)
	}
	// Wrong material must reject.
	u = skillMaterialUse{}
	if _, _, err := u.apply(scene, role.ID, 2, characters.DiscardRequest{Reason: 5, Space: 0, Slot: 363, Template: 3034, Count: 2, Body: []byte{2}}); err == nil {
		t.Fatal("mismatched selection must reject")
	}
}
