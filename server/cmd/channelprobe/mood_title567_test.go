package main

import (
	"context"
	"encoding/binary"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
)

func stubTitleEmotionRewards(t *testing.T, quests ...int32) {
	t.Helper()
	prev := titleEmotionRewards
	t.Cleanup(func() { titleEmotionRewards = prev })
	intTok := func(v int32) pvf.Token { return pvf.Token{Type: 0, Value: v} }
	label := func(s string) pvf.Token { return pvf.Token{Type: 3, Text: s} }
	str := func(s string) pvf.Token { return pvf.Token{Type: 6, Text: s} }
	tokens := []pvf.Token{label("[title collection info]"), str("general"), intTok(20)}
	for i, q := range quests {
		tokens = append(tokens, intTok(int32(i)), intTok(0), intTok(q), intTok(1), intTok(0))
	}
	tokens = append(tokens, label("[/title collection info]"))
	tokens = append(tokens, label("[section]"), str("general"),
		label("[section icon]"), str("icon"), intTok(0),
		label("[give emotion]"), intTok(12),
		label("[/section]"))
	titleEmotionRewards = catalog.ParseTitleEmotionRewards(tokens)
}

func TestMoodUnlockedMoodsCoversAllSpecialMoods(t *testing.T) {
	env, _ := newDnlEnv(t, 8501)
	moods := moodUnlockedMoods(env)
	if len(moods) != 38 || moods[0] != 10 || moods[len(moods)-1] != 47 {
		t.Fatalf("default moods=%v want 10..47", moods)
	}
	// 额外记录解锁的高编号心情也并入列表。
	env.event = func(map[string]any) {}
	if err := env.save("mood.unlocked", map[uint16]bool{60: true}); err != nil {
		t.Fatal(err)
	}
	moods = moodUnlockedMoods(env)
	if len(moods) != 39 || moods[len(moods)-1] != 60 {
		t.Fatalf("with extra unlock=%v", moods)
	}
}

func TestSendMoodAndTitleSyncOrderAndBodies(t *testing.T) {
	env, sent := newDnlEnv(t, 8502)
	stubTitleEmotionRewards(t, 6532, 6761)
	if err := sendMoodAndTitleSync(env); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 2 {
		t.Fatalf("packets=%+v want 2", *sent)
	}
	if (*sent)[0].kind != 0 || (*sent)[0].id != 345 {
		t.Fatalf("first packet=%+v want 345", (*sent)[0])
	}
	sync345 := (*sent)[0].body
	if got := binary.LittleEndian.Uint32(sync345[0:4]); got != 2 {
		t.Fatalf("345 count=%d want 2", got)
	}
	if got := binary.LittleEndian.Uint32(sync345[4:8]); got != 6532 {
		t.Fatalf("345 first quest=%d want 6532", got)
	}
	if got := binary.LittleEndian.Uint32(sync345[14:18]); got != 6761 {
		t.Fatalf("345 second quest=%d want 6761", got)
	}
	page := (*sent)[1]
	if page.kind != 0 || page.id != 1545 {
		t.Fatalf("second packet=%+v want 1545", page)
	}
	if page.body[0] != 5 {
		t.Fatalf("page=%d want 5", page.body[0])
	}
	if got := binary.LittleEndian.Uint16(page.body[3:5]); got != 38 {
		t.Fatalf("mood count=%d want 38", got)
	}
	if got := binary.LittleEndian.Uint32(page.body[5:9]); got != 10 {
		t.Fatalf("first mood=%d want 10", got)
	}
	if got := binary.LittleEndian.Uint32(page.body[5+37*8 : 5+37*8+4]); got != 47 {
		t.Fatalf("last mood=%d want 47", got)
	}
}

func TestMoodSelectAllowsSpecialMoodsUpTo47(t *testing.T) {
	env, _ := newDnlEnv(t, 8503)
	ctx := context.Background()
	for _, mood := range []uint16{1, 9, 10, 33, 39, 47} {
		if !cn115MoodSelect(env, mood) {
			t.Fatalf("mood %d should be selectable", mood)
		}
		// 选择应已持久化(cn115MoodSelect 直接写 2 字节 u16,不经过 JSON)。
		raw, ok, err := env.store.CompatRead(ctx, env.roleID(), "mood.selected")
		if err != nil || !ok || len(raw) != 2 {
			t.Fatalf("mood %d not persisted: ok=%v len=%d err=%v", mood, ok, len(raw), err)
		}
		if got := binary.LittleEndian.Uint16(raw); got != mood {
			t.Fatalf("selected=%d want %d", got, mood)
		}
	}
	if cn115MoodSelect(env, 48) {
		t.Fatal("mood 48 requires an unlock")
	}
	if err := env.save("mood.unlocked", map[uint16]bool{48: true}); err != nil {
		t.Fatal(err)
	}
	if !cn115MoodSelect(env, 48) {
		t.Fatal("unlocked mood 48 should be selectable")
	}
	if !cn115MoodSelect(env, 0) {
		t.Fatal("mood 0 clears the selection")
	}
	_ = ctx
	// 确认 1545 页面构造与常量一致(防止 5/9 页混用)。
	if body := gamewire.MoodOwnedPageBody(nil); body[0] != 5 || len(body) != 16 {
		t.Fatalf("empty page=%x", body)
	}
}
