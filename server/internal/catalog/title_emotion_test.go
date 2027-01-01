package catalog

import (
	"reflect"
	"testing"

	"dnflocal/internal/pvf"
)

func TestParseTitleEmotionRewards(t *testing.T) {
	intTok := func(v int32) pvf.Token { return pvf.Token{Type: 0, Value: v} }
	label := func(s string) pvf.Token { return pvf.Token{Type: 3, Text: s} }
	str := func(s string) pvf.Token { return pvf.Token{Type: 6, Text: s} }

	tokens := []pvf.Token{
		label("[title collection info]"),
		str("general"),
		intTok(20), // size
		// slot 0, flag 0, quest 6501, 1, reward
		intTok(0), intTok(0), intTok(6501), intTok(1), intTok(26596),
		// slot 1, flag 0, quest 6502, 1, reward
		intTok(1), intTok(0), intTok(6502), intTok(1), intTok(26597),
		// slot 2, flag -1 (empty)
		intTok(2), intTok(-1),
		// slot 10 -> block 1, quest 6510
		intTok(10), intTok(0), intTok(6510), intTok(1), intTok(26600),
		label("[/title collection info]"),
		// section: two blocks for "general" -> emotions 12 then 15
		label("[section]"),
		str("general"),
		label("[section icon]"), str("icon.img"), intTok(0),
		label("[section name]"), str("name"),
		label("[give emotion]"), intTok(12),
		label("[reward type]"), label("[/reward type]"),
		label("[section icon]"), str("icon.img"), intTok(1),
		label("[section name]"), str("name"),
		label("[give emotion]"), intTok(15),
		label("[reward type]"), label("[/reward type]"),
		label("[/section]"),
	}
	r := ParseTitleEmotionRewards(tokens)
	if r.Count() != 3 {
		t.Fatalf("count=%d want 3", r.Count())
	}
	if got := r.QuestIDs(); !reflect.DeepEqual(got, []int{6501, 6502, 6510}) {
		t.Fatalf("quests=%v", got)
	}
	if got := r.Emotions(); !reflect.DeepEqual(got, []uint16{12, 15}) {
		t.Fatalf("emotions=%v", got)
	}
	if e, ok := r.EmotionOf(6501); !ok || e != 12 {
		t.Fatalf("6501 -> %d,%v", e, ok)
	}
	if e, ok := r.EmotionOf(6510); !ok || e != 15 {
		t.Fatalf("6510 -> %d,%v", e, ok)
	}
	if _, ok := r.EmotionOf(9999); ok {
		t.Fatal("unknown quest must not map")
	}
}
