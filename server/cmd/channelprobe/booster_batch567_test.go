package main

import (
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
	"reflect"
	"testing"
)

func TestBoosterBatchPlanner567(t *testing.T) {
	p := characters.BoosterBatch567{Template: 10407640, Total: 675, Limit: 500, Key: "test:1"}
	if !p.ValidFor(10407640, 675) || !reflect.DeepEqual(p.Chunks(), []uint32{500, 175}) {
		t.Fatal(p.Chunks())
	}
	if !boosterBatchAllowed567(10407640, 675, []characters.BoosterBatch567{p}) || boosterBatchAllowed567(10407641, 675, []characters.BoosterBatch567{p}) {
		t.Fatal("wrong item")
	}
	if boosterBatchAllowed567(10407640, 675, nil) {
		t.Fatal("legacy caller opened over 100")
	}
	p.Limit = 1500
	if !reflect.DeepEqual(p.Chunks(), []uint32{675}) {
		t.Fatal(p.Chunks())
	}
	p.Limit = 1
	if p.ValidFor(10407640, 675) {
		t.Fatal("single-only accepted")
	}
}
func TestBoosterBatchDisplayWire567(t *testing.T) {
	rows := make([]characters.BoosterGranted, 675)
	for i := range rows {
		rows[i] = characters.BoosterGranted{Template: 10362429, Count: 1, Slot: uint16(i%50 + 121)}
	}
	g, e := aggregateBoosterDisplay567(rows)
	if e != nil || len(g) != 1 || g[0].Count != 675 || rows[0].Count != 1 {
		t.Fatal(g, e)
	}
	b := gamewire.UsedBooster(95, 10407640, g)
	if len(b) != 34 || binary.LittleEndian.Uint16(b[17:]) != 1 || binary.LittleEndian.Uint32(b[23:]) != 675 {
		t.Fatal(b)
	}
}
