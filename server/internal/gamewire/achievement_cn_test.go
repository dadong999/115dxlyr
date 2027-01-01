package gamewire

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestAchievementNoticeCNLayout(t *testing.T) {
	cats := []AchievementCategoryRowCN{{1, 0, 150}, {100, 0, 150}, {200, 0, 0}, {300, 0, 0}, {400, 0, 0}, {500, 0, 0}}
	entries := []AchievementEntryRowCN{{ID: 4, Stage: 2, Progress: 10}, {ID: 5, Stage: 1, Progress: 3}}
	body := AchievementNoticeCN(cats, entries, 150, 10, 0.25)
	want := 4 + 6*12 + 4 + 2*20 + 10
	if len(body) != want {
		t.Fatalf("len=%d want %d", len(body), want)
	}
	if n := binary.LittleEndian.Uint32(body[0:4]); n != 6 {
		t.Fatalf("category count=%d", n)
	}
	if id, x, y := binary.LittleEndian.Uint32(body[4:8]), binary.LittleEndian.Uint32(body[8:12]), binary.LittleEndian.Uint32(body[12:16]); id != 1 || x != 0 || y != 150 {
		t.Fatalf("category row=%d,%d,%d", id, x, y)
	}
	off := 4 + 6*12
	if n := binary.LittleEndian.Uint32(body[off : off+4]); n != 2 {
		t.Fatalf("entry count=%d", n)
	}
	e0 := body[off+4 : off+24]
	if id, stage, prog := int32(binary.LittleEndian.Uint32(e0[0:4])), int32(binary.LittleEndian.Uint32(e0[4:8])), int32(binary.LittleEndian.Uint32(e0[8:12])); id != 4 || stage != 2 || prog != 10 {
		t.Fatalf("entry0=%d,%d,%d", id, stage, prog)
	}
	tail := body[off+4+2*20:]
	if total := binary.LittleEndian.Uint32(tail[0:4]); total != 150 {
		t.Fatalf("total=%d", total)
	}
	if rep := binary.LittleEndian.Uint16(tail[4:6]); rep != 10 {
		t.Fatalf("reputation=%d", rep)
	}
	if pct := math.Float32frombits(binary.LittleEndian.Uint32(tail[6:10])); pct != 0.25 {
		t.Fatalf("percent=%v", pct)
	}
}
