package gamewire

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestCharacterPassUnbound567NativeDefault(t *testing.T) {
	for event, wantOp := range map[uint32]uint16{802: 2096, 2698: 2393} {
		op, b := CharacterPassUnbound567(event)
		if op != wantOp || len(b) != 1978 || int32(binary.LittleEndian.Uint32(b[23:27])) != -1 || binary.LittleEndian.Uint16(b[1:3]) != 1 {
			t.Fatalf("event %d malformed status %d/%d", event, op, len(b))
		}
		want := make([]byte, 1978)
		want[1] = 1
		copy(want[23:27], []byte{255, 255, 255, 255})
		if !bytes.Equal(b, want) {
			t.Fatalf("event %d changed native default fields", event)
		}
		for i := 0; i < 71; i++ {
			if int32(i) == int32(binary.LittleEndian.Uint32(b[23:27])) {
				t.Fatalf("false icon on role %d", i)
			}
		}
	}
	if op, b := CharacterPassUnbound567(2762); op != 0 || b != nil {
		t.Fatal("other pass system accepted")
	}
}
