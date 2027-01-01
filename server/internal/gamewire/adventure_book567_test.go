package gamewire

import (
	"encoding/binary"
	"encoding/hex"
	"testing"
)

func TestAdventureBookWire567(t *testing.T) {
	raw, _ := hex.DecodeString("fe0000000001000000001e0000000000")
	q, e := DecodeAdventureBook567(raw)
	if e != nil || q.Book != 1 || q.Slot != 30 || q.Operation != 0 || q.Space != 0 {
		t.Fatal(q, e)
	}
	good := AdventureBookReply567(true, q, 100261068)
	bad := AdventureBookReply567(false, q, 0)
	if len(good) != 13 || len(bad) != 15 || good[0] != 1 || bad[0] != 0 || binary.LittleEndian.Uint32(good[9:]) != 100261068 || binary.LittleEndian.Uint32(bad[7:]) != 1 {
		t.Fatal(good, bad)
	}
	raw[15] = 1
	if _, e = DecodeAdventureBook567(raw); e == nil {
		t.Fatal("bad padding accepted")
	}
	var counts [12]uint32
	counts[7] = 28
	counts[10] = 28
	b := StarShardSnapshot567(counts, 4)
	if len(b) != 104 || binary.LittleEndian.Uint32(b[7*8:]) != 10415222 || binary.LittleEndian.Uint32(b[7*8+4:]) != 28 || binary.LittleEndian.Uint32(b[96:]) != 10415214 || binary.LittleEndian.Uint32(b[100:]) != 4 {
		t.Fatal("bad star shard snapshot")
	}
}

func TestCommonStarShardWire567(t *testing.T) {
	var counts [12]uint32
	counts[0] = 24
	counts[11] = 12
	for _, common := range []uint32{0, 4, 20, 9999} {
		b := StarShardSnapshot567(counts, common)
		if len(b) != 104 || binary.LittleEndian.Uint32(b[96:]) != 10415214 || binary.LittleEndian.Uint32(b[100:]) != common {
			t.Fatal(common, b)
		}
		for i, n := range counts {
			if binary.LittleEndian.Uint32(b[i*8:]) != 10415215+uint32(i) || binary.LittleEndian.Uint32(b[i*8+4:]) != n {
				t.Fatal("common changed set balance")
			}
		}
	}
}
