package gamewire

import (
	"encoding/binary"
	"testing"
)

func TestMoodOwnedPageBodyFormat(t *testing.T) {
	moods := []uint16{10, 11, 12}
	body := MoodOwnedPageBody(moods)
	wantLen := (5 + 8*len(moods) + 5 + 7) &^ 7 // 32
	if len(body) != wantLen {
		t.Fatalf("len=%d want %d", len(body), wantLen)
	}
	if body[0] != 5 {
		t.Fatalf("page=%d want 5", body[0])
	}
	if got := binary.LittleEndian.Uint16(body[1:3]); got != 0 {
		t.Fatalf("character count=%d want 0", got)
	}
	if got := binary.LittleEndian.Uint16(body[3:5]); got != uint16(len(moods)) {
		t.Fatalf("account count=%d want %d", got, len(moods))
	}
	for i, mood := range moods {
		at := 5 + i*8
		if got := binary.LittleEndian.Uint32(body[at : at+4]); got != uint32(mood) {
			t.Fatalf("mood[%d]=%d want %d", i, got, mood)
		}
		if got := binary.LittleEndian.Uint32(body[at+4 : at+8]); got != 0 {
			t.Fatalf("mood[%d] pad=%d want 0", i, got)
		}
	}
	for i := 5 + len(moods)*8; i < len(body); i++ {
		if body[i] != 0 {
			t.Fatalf("trailer byte %d=%d want 0", i, body[i])
		}
	}
	// 38 个特殊心情(10..47) -> (5+304+5+7)&^7 = 320 字节。
	all := make([]uint16, 0, 38)
	for m := uint16(10); m <= 47; m++ {
		all = append(all, m)
	}
	if got := len(MoodOwnedPageBody(all)); got != 320 {
		t.Fatalf("38 moods len=%d want 320", got)
	}
}

func TestTitleAchievementSyncBodyFormat(t *testing.T) {
	entries := []TitleAchievementSyncEntry{{QuestID: 6532}, {QuestID: 6761, Remaining: 0}}
	body := TitleAchievementSyncBody(entries)
	// 4 + 2*10 + 16 = 40, 8 字节对齐。
	if len(body) != 40 {
		t.Fatalf("len=%d want 40", len(body))
	}
	if got := binary.LittleEndian.Uint32(body[0:4]); got != 2 {
		t.Fatalf("count=%d want 2", got)
	}
	if got := binary.LittleEndian.Uint32(body[4:8]); got != 6532 {
		t.Fatalf("entry0 quest=%d", got)
	}
	if got := binary.LittleEndian.Uint32(body[8:12]); got != 0 {
		t.Fatalf("entry0 remaining=%d want 0", got)
	}
	if got := binary.LittleEndian.Uint32(body[14:18]); got != 6761 {
		t.Fatalf("entry1 quest=%d", got)
	}
	for i := 24; i < 40; i++ {
		if body[i] != 0 {
			t.Fatalf("trailer byte %d=%d want 0", i, body[i])
		}
	}
}
