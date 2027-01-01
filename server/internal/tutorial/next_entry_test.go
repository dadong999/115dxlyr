package tutorial

import (
	"dnflocal/internal/catalog"
	"testing"
)

func TestNextEntryRestoresContextBeforeMap(t *testing.T) {
	s := Session{Gate: true, Normal: true, Dungeon: catalog.Dungeon{ID: 13, NoFatigue: true}, Room: catalog.Room{ID: 57912}, Actor: 10}
	p, e := s.StartAfterResult()
	if e != nil {
		t.Fatal(e)
	}
	// 27(准备) → 28(副本信息) → 29(起始房间) → 3(场景用户状态,对照 C# InstallRoom 后的 SendDungeonUserStateAsync)。
	if len(p) != 4 || p[0].ID != 27 || len(p[0].Body) != 45 || p[1].ID != 28 || p[2].ID != 29 || p[3].ID != 3 || len(p[3].Body) != 16 {
		t.Fatal("next entry lacks context or wrong order")
	}
	if _, e = s.StartAfterResult(); e == nil {
		t.Fatal("duplicate entry accepted")
	}
}
