package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"

	"dnflocal/internal/characters"
)

func TestPrimerTitleSyncCommittedRows567(t *testing.T) {
	configureOathFameTest567(t)
	raw, e := hex.DecodeString("34010000000331003030ff0500000000ffffffff01000000032600bd01fc0500000000ffffffff032700e056ff0500000000ffffffff032800e056ff0500000000ffffffff032900bc01fc0500000000ffffffff032a00bc01fc0500000000ffffffff032b00bc01fc0500000000ffffffff032c00bc01fc0500000000ffffffff032d00bc01fc0500000000ffffffff032e00bc01fc0500000000ffffffff032f00bc01fc0500000000ffffffff033000b801fc0500000000ffffffff000000")
	if e != nil {
		t.Fatal(e)
	}
	req, e := parsePrimer567(raw)
	if e != nil {
		t.Fatal(e)
	}
	var rows []characters.Item
	for slot, r := range req.rows {
		b := make([]byte, 212)
		binary.LittleEndian.PutUint16(b, slot)
		binary.LittleEndian.PutUint32(b[2:], r.item)
		rows = append(rows, characters.Item{ID: int64(slot), Space: 3, Slot: slot, Template: r.item, State: b})
	}
	// Send actual committed equipment, not the requested preview. Change the
	// request to a lower named oath but keep real mist (authorized substitution).
	binary.LittleEndian.PutUint32(raw[8:], 100610044)
	// Unrelated gear must never enter this targeted refresh.
	rows = append(rows, characters.Item{ID: 99, Space: 3, Slot: 12, Template: 101040834})
	before := append([]byte(nil), rows[0].State...)
	p, e := primerTitleSync567(raw, rows, oathSet567.gear, 115)
	if e != nil {
		t.Fatal(e)
	}
	if len(p) != 12 {
		t.Fatal(len(p))
	}
	for i, v := range p {
		b := v.Body
		if v.Kind != 0 || v.ID != 14 || len(b) != 215 || b[0] != 3 || binary.LittleEndian.Uint16(b[1:3]) != 1 {
			t.Fatal("wrong native delta")
		}
		slot := uint16(38 + i)
		if binary.LittleEndian.Uint16(b[3:5]) != slot || binary.LittleEndian.Uint32(b[5:9]) != req.rows[slot].item {
			t.Fatal("stale delta", slot, b[3:9])
		}
	}
	if !bytes.Equal(rows[0].State, before) {
		t.Fatal("mutated equipment")
	}
	if _, e = primerTitleSync567(raw, rows[1:], oathSet567.gear, 115); e == nil {
		t.Fatal("missing committed target accepted")
	}
	ok := req.result(true)
	seq, e := primerTitleCompletion567(raw, rows, oathSet567.gear, 115, ok)
	if e != nil || len(seq) != 13 || seq[12].Kind != 1 || seq[12].ID != 2381 || !bytes.Equal(seq[12].Body, ok) {
		t.Fatal("wrong completion sequence", seq, e)
	}
	for i, v := range p {
		if seq[i].Kind != 0 || seq[i].ID != 14 || !bytes.Equal(v.Body, seq[i].Body) {
			t.Fatal("slot delta not before success", i)
		}
	}
	fail := req.result(false)
	seq, e = primerTitleCompletion567(nil, nil, nil, 0, fail)
	if e != nil || len(seq) != 1 || seq[0].Kind != 1 || seq[0].ID != 2381 || !bytes.Equal(seq[0].Body, fail) {
		t.Fatal("failed request sent inventory update", seq, e)
	}

}
