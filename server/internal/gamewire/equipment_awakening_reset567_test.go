package gamewire

import (
	"encoding/binary"
	"testing"
)

func TestAwakeningResetWire567(t *testing.T) {
	var body [16]byte
	body[1] = 1
	binary.LittleEndian.PutUint32(body[2:], 0xffffffff)
	binary.LittleEndian.PutUint16(body[7:], 9)
	binary.LittleEndian.PutUint32(body[9:], 0xffffffff)
	req, err := DecodeAwaken567(body[:])
	if err != nil || !req.Reset || req.Slot != 9 || req.Space != 0 {
		t.Fatal("invalid bag reset", req, err)
	}
	for _, pos := range []int{1, 2, 6, 7, 8, 9} {
		bad := body
		bad[pos] = 0x80
		if pos == 7 {
			bad[pos] = 8
		}
		if _, err := DecodeAwaken567(bad[:]); err == nil {
			t.Fatalf("accepted invalid field at %d", pos)
		}
	}
}
