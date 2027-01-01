package main

import (
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

func emblemItemGrade(id uint32, grade int32) catalog.Item {
	return catalog.Item{ID: id, Stackable: true, Source: catalog.Script{Cells: []pvf.Token{
		{Type: 3, Text: "[name]"},
		{Type: 6, Text: "徽章"},
		{Type: 3, Text: "[grade]"},
		{Type: 0, Value: grade},
	}}}
}

func TestStarEmblemItemFameByGrade(t *testing.T) {
	cases := []struct {
		grade int32
		want  uint32
	}{
		{1, 20}, {2, 35}, {3, 50}, {4, 232}, {7, 65}, {8, 80},
	}
	for _, c := range cases {
		if got := starEmblemItemFame(emblemItemGrade(uint32(1000+c.grade), c.grade)); got != c.want {
			t.Fatalf("grade %d fame=%d want %d", c.grade, got, c.want)
		}
	}
	// 未知品级且脚本没有名望字段 -> 0。
	if got := starEmblemItemFame(emblemItemGrade(2000, 5)); got != 0 {
		t.Fatalf("unknown grade fame=%d want 0", got)
	}
	// 未知品级但有 [fame value] -> 回退到通用基础名望。
	fallback := catalog.Item{ID: 2001, Stackable: true, Source: catalog.Script{Cells: []pvf.Token{
		{Type: 3, Text: "[grade]"}, {Type: 0, Value: 5},
		{Type: 3, Text: "[fame value]"}, {Type: 0, Value: 123},
	}}}
	if got := starEmblemItemFame(fallback); got != 123 {
		t.Fatalf("fallback fame=%d want 123", got)
	}
}

func TestEmblemBoardFameSumsOrdinaryAndTopTwoPlatinum(t *testing.T) {
	items := map[uint32]catalog.Item{
		1: emblemItemGrade(1, 8), // 神圣 80
		2: emblemItemGrade(2, 4), // 白金 232 -> 普通槽也全额
		3: emblemItemGrade(3, 3), // 灿烂 50
		4: emblemItemGrade(4, 1), // 普通 20
		5: emblemItemGrade(5, 2), // 华丽 35
		6: emblemItemGrade(6, 7), // 玲珑 65
	}
	lookup := func(id uint32) (catalog.Item, bool) {
		it, ok := items[id]
		return it, ok
	}
	var board characters.EmblemBoard567
	// 普通槽 0..4:80 + 232 = 312
	board[0][0] = 1
	board[1][0] = 2
	// 白金槽 5..6 共 4 枚:50/20/35/65 -> 只取最高的 65+50 = 115
	board[5][0] = 3
	board[5][1] = 4
	board[6][0] = 5
	board[6][1] = 6
	if got := emblemBoardFame(board, lookup); got != 312+115 {
		t.Fatalf("board fame=%d want 427", got)
	}
	// 空盘为 0。
	var empty characters.EmblemBoard567
	if got := emblemBoardFame(empty, lookup); got != 0 {
		t.Fatalf("empty board fame=%d want 0", got)
	}
}
