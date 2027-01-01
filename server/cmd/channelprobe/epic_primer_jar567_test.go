package main

import (
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"encoding/binary"
	"encoding/hex"
	"reflect"
	"testing"
)

func TestEpicPrimerJar567Actual(t *testing.T) {
	src := heldSelectionTestSource(t)
	pool, e := src.tickets.EpicPrimerJarPool567()
	if e != nil || len(pool) != 12 {
		t.Fatal(len(pool), e)
	}
	s, id, _ := ceraPackageBuyer(t, catalog.EpicPrimerJar567)
	if e = s.OpenQuests(t.Context()); e != nil {
		t.Fatal(e)
	}
	rows, _ := s.Items(t.Context(), id)
	var slot uint16
	for _, i := range rows {
		if i.Template == catalog.EpicPrimerJar567 {
			slot = i.Slot
		}
	}
	if slot == 0 {
		t.Fatal("missing jar")
	}
	p, _ := hex.DecodeString("00006e0000000000")
	binary.LittleEndian.PutUint16(p[2:], slot)
	var packets [][]byte
	var codes []uint16
	send := func(k byte, c uint16, b []byte) error {
		codes = append(codes, c)
		packets = append(packets, b)
		return nil
	}
	log := func(map[string]any) {}
	role := characters.Role{ID: id, Level: 115}
	before, _ := s.Items(t.Context(), id)
	handled, ok := handleEpicPrimerJar567(s, role, p, "no-town", false, src.tickets, send, log)
	after, _ := s.Items(t.Context(), id)
	if !handled || !ok || !reflect.DeepEqual(before, after) || len(packets) != 1 || packets[0][0] != 0 {
		t.Fatal("invalid town consumed")
	}
	packets = nil
	codes = nil
	handled, ok = handleEpicPrimerJar567(s, role, p, "captured", true, src.tickets, send, log)
	if !handled || !ok || !reflect.DeepEqual(codes, []uint16{27, 13}) || len(packets[0]) != 224 || packets[0][0] != 1 {
		t.Fatal(handled, ok, codes, packets)
	}
	result := binary.LittleEndian.Uint32(packets[0][5:])
	found := false
	for _, v := range pool {
		if v.Item == result {
			found = true
		}
	}
	if !found || binary.LittleEndian.Uint32(packets[0][215:]) != 1 {
		t.Fatal(result)
	}
	after, _ = s.Items(t.Context(), id)
	if len(after) != 1 || after[0].Template != result || after[0].ID <= 0 {
		t.Fatal(after)
	}
	first := append([]byte(nil), packets[0]...)
	packets = nil
	codes = nil
	handled, ok = handleEpicPrimerJar567(s, role, p, "captured", true, src.tickets, send, log)
	replay, _ := s.Items(t.Context(), id)
	if !handled || !ok || !reflect.DeepEqual(first, packets[0]) || !reflect.DeepEqual(after, replay) {
		t.Fatal("duplicate")
	}
}
