package gamewire

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestUserStateCNFrames(t *testing.T) {
	scene := UserStateSceneCN(0x1234)
	if len(scene) != 16 || scene[0] != 1 || binary.LittleEndian.Uint16(scene[1:3]) != 0x1234 || scene[3] != 1 {
		t.Fatalf("scene state=%x", scene)
	}
	for _, b := range scene[4:] {
		if b != 0 {
			t.Fatalf("scene state tail not zero: %x", scene)
		}
	}
	dungeon := UserStateDungeonCN(0x1234)
	wantPrefix := []byte{1, 0x34, 0x12, 1, 0x57, 0x41, 0xc0, 0x9b, 0x35}
	if len(dungeon) != 16 || !bytes.Equal(dungeon[:9], wantPrefix) {
		t.Fatalf("dungeon state=%x", dungeon)
	}
	for _, b := range dungeon[9:] {
		if b != 0 {
			t.Fatalf("dungeon state tail not zero: %x", dungeon)
		}
	}
}
