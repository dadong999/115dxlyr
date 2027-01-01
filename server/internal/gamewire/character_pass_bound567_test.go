package gamewire

import (
	"encoding/binary"
	"testing"
)

func TestCharacterPassBoundInitial567(t *testing.T) {
	d := [4]uint32{1, 5, 11, 18}
	w := [5]uint32{3, 4, 5, 6, 19}
	for event, want := range map[uint32]uint16{802: 2096, 2698: 2393} {
		op, b := CharacterPassBoundInitial567(event, 68, d, w)
		if op != want || len(b) != 1978 || b[0] != 1 || binary.LittleEndian.Uint16(b[1:]) != 1 || binary.LittleEndian.Uint32(b[23:]) != 68 {
			t.Fatal(event, op, len(b))
		}
		for i, id := range d {
			if got := binary.LittleEndian.Uint32(b[29+16*i:]); got != id {
				t.Fatal(got, id)
			}
		}
		for i, id := range w {
			if got := binary.LittleEndian.Uint32(b[93+16*i:]); got != id {
				t.Fatal(got, id)
			}
		}
		for i := 0; i < 71; i++ {
			if (uint32(i) == binary.LittleEndian.Uint32(b[23:])) != (i == 68) {
				t.Fatal(i)
			}
		}
	}
	d[3] = d[0]
	if op, b := CharacterPassBoundInitial567(802, 68, d, w); op != 0 || b != nil {
		t.Fatal("duplicate mission")
	}
}
func TestCharacterPassBoundProgress567(t *testing.T) {
	d := [4]CharacterPassMission567{{1, 1, 1}, {5, 2, 4}, {11, 4, 30}, {18, 0, 8}}
	w := [5]CharacterPassMission567{{3, 9, 9}, {4, 1, 10}, {5, 17, 150}, {6, 0, 10}, {19, 72, 100}}
	for _, event := range []uint32{802, 2698} {
		_, b := CharacterPassBound567(event, 68, 3, 1100, true, d, w, [2]uint64{3, 1})
		if len(b) != 1978 || b[0] != 2 || binary.LittleEndian.Uint16(b[1:]) != 3 || binary.LittleEndian.Uint32(b[3:]) != 1100 || binary.LittleEndian.Uint32(b[29+4:]) != 1 || binary.LittleEndian.Uint32(b[29+8:]) != 2 || binary.LittleEndian.Uint32(b[45+4:]) != 2 || binary.LittleEndian.Uint32(b[45+8:]) != 0 || binary.LittleEndian.Uint32(b[93+8:]) != 2 {
			t.Fatal("invalid projected progress")
		}
		if b[1773] != 0 || b[1774] != 1 || b[1775] != 1 || b[1776] != 0 || b[1873] != 0 || b[1874] != 1 || b[1875] != 0 {
			t.Fatal("one-based reward flags")
		}
	}
	if op, b := CharacterPassBound567(802, 68, 1, 100, false, d, w, [2]uint64{0, 1}); op != 0 || b != nil {
		t.Fatal("nonpaid premium receipt accepted")
	}
}
