package gamewire

import (
	"encoding/binary"
	"testing"
)

func TestBuffSwapRequestParseAndResult(t *testing.T) {
	// 实测抓包:skill 306, target 50, space 50, slot 0xffff, 末尾 2 字节填充。
	body := []byte{0x32, 0x01, 0x32, 0x32, 0xff, 0xff, 0x00, 0x00}
	req, err := ParseBuffSwapRequest(body)
	if err != nil || req.Skill != 306 || req.Target != 50 || req.Space != 50 || req.Slot != 0xffff || !req.Empty() {
		t.Fatalf("parse = %+v err=%v", req, err)
	}
	if _, err = ParseBuffSwapRequest(body[:7]); err == nil {
		t.Fatal("7-byte request accepted")
	}
	if req, err = ParseBuffSwapRequest([]byte{0x2d, 0x01, 14, 0, 5, 0}); err != nil || req.Empty() || req.Target != 14 || req.Slot != 5 {
		t.Fatalf("6-byte item request = %+v err=%v", req, err)
	}
	ok := BuffSwapResult(true, BuffSwapErrorCode)
	if len(ok) != 8 || ok[0] != 1 || ok[1] != 0 {
		t.Fatalf("success result = %x", ok)
	}
	bad := BuffSwapResult(false, BuffSwapErrorCode)
	if len(bad) != 8 || bad[0] != 0 || binary.LittleEndian.Uint16(bad[1:3]) != 19 || bad[3] != 0 {
		t.Fatalf("failure result = %x", bad)
	}
}

func TestBuffSwapSnapshotLayout(t *testing.T) {
	empty, err := BuffSwapSnapshot(0, nil)
	if err != nil || len(empty) != 16 || binary.LittleEndian.Uint16(empty[0:2]) != 0 || empty[2] != 0 || empty[3] != 0 {
		t.Fatalf("empty snapshot = %x err=%v", empty, err)
	}
	body, err := BuffSwapSnapshot(306, []BuffSwapEntry{{Target: 14, Space: 0, Slot: 25}, {Target: 12, Space: 2, Slot: 3}})
	if err != nil {
		t.Fatal(err)
	}
	// (3 + 5*2 + 15)/16*16 = 28/16=1*16 = 16。
	if len(body) != 16 || binary.LittleEndian.Uint16(body[0:2]) != 306 || body[2] != 2 {
		t.Fatalf("snapshot header = %x", body)
	}
	if body[3] != 1 || body[4] != 14 || body[5] != 0 || binary.LittleEndian.Uint16(body[6:8]) != 25 {
		t.Fatalf("snapshot entry 0 = %x", body[3:8])
	}
	if body[8] != 1 || body[9] != 12 || body[10] != 2 || binary.LittleEndian.Uint16(body[11:13]) != 3 {
		t.Fatalf("snapshot entry 1 = %x", body[8:13])
	}
	// (3 + 5*5 + 15) / 16 * 16 = 43 / 16 * 16 = 32(与 C# 公式一致)。
	many := make([]BuffSwapEntry, 5)
	for i := range many {
		many[i] = BuffSwapEntry{Target: byte(i + 1), Space: 0, Slot: uint16(i)}
	}
	if big, err := BuffSwapSnapshot(1, many); err != nil || len(big) != 32 {
		t.Fatalf("aligned snapshot len = %d err=%v", len(big), err)
	}
	if _, err := BuffSwapSnapshot(1, []BuffSwapEntry{{Target: 50, Space: 0, Slot: 1}}); err == nil {
		t.Fatal("target 50 entry accepted")
	}
	if _, err := BuffSwapSnapshot(1, []BuffSwapEntry{{Target: 1, Space: 0, Slot: 1}, {Target: 1, Space: 0, Slot: 2}}); err == nil {
		t.Fatal("duplicate target accepted")
	}
}
