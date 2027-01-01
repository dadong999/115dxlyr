package main

import (
	"bytes"
	"reflect"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/tutorial"
	"dnflocal/internal/world"
)

func TestDestiny3SettledExitCaptured567(t *testing.T) {
	// Stage86 capture #1416 C2501=16 zeros, #1417 C72=010201+13 zeros.
	// Exercise two role IDs so no role-specific exception is introduced.
	for _, role := range []int64{1, 69} {
		scene := tutorial.Session{Actor: uint16(role), Role: role, Active: true, Loaded: true, Normal: true, Gate: true, Dungeon: catalog.Dungeon{ID: catalog.Destiny3DungeonID}}
		run := destiny3Run{scene: &scene, finished: true, completed: 5, earned: 4390}
		if _, err := run.endless(2501, make([]byte, 16)); err != nil {
			t.Fatal(err)
		}
		capture := []byte{1, 2, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
		if !destiny3SettledExit567(true, &run, &scene, role, capture) {
			t.Fatal("real exit rejected", role)
		}
		for _, tc := range []struct {
			current bool
			id      int64
			request []byte
		}{{false, role, capture}, {true, role + 1, capture}, {true, role, []byte{1, 2, 1}}, {true, role, append(bytes.Clone(capture[:15]), 1)}} {
			if destiny3SettledExit567(tc.current, &run, &scene, tc.id, tc.request) {
				t.Fatal("unrelated exit selected", tc)
			}
		}
		bad := run
		bad.finished = false
		if destiny3SettledExit567(true, &bad, &scene, role, capture) {
			t.Fatal("unfinished selected")
		}
		bad = run
		bad.completed--
		if destiny3SettledExit567(true, &bad, &scene, role, capture) {
			t.Fatal("incomplete selected")
		}
		bad = run
		bad.continuation = destiny3Endless
		if destiny3SettledExit567(true, &bad, &scene, role, capture) {
			t.Fatal("endless selected")
		}
		wrong := scene
		wrong.Dungeon.ID++
		bad = run
		bad.scene = &wrong
		if destiny3SettledExit567(true, &bad, &wrong, role, capture) {
			t.Fatal("wrong dungeon selected")
		}
		town := world.Session{Role: characters.Role{ID: role, Fatigue: 188, FatigueUsed: 104}, Position: characters.Position{Town: catalog.Destiny3Town, Area: 0, X: 672, Y: 357}}
		packets, err := normalReturnPackets(&scene, &town)
		if err != nil {
			t.Fatal(err)
		}
		if len(packets) != 5 || packets[1].ID != 42 || packets[1].Kind != 1 {
			t.Fatal("ordinary return changed", packets)
		}
		fixed := destiny3ReturnPackets567(packets, true)
		expected := append(append([]entryPacket{}, packets[:1]...), packets[2:]...)
		if !reflect.DeepEqual(fixed, expected) || !reflect.DeepEqual(destiny3ReturnPackets567(packets, false), packets) || len(packets) != 5 {
			t.Fatal("server placement/fatigue/state altered")
		}
		if scene.Active || run.earned != 4390 || run.completed != 5 || destiny3SettledExit567(true, &run, &scene, role, capture) {
			t.Fatal("settlement mutated or replay eligible")
		}
	}
}
