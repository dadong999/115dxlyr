package catalog

import (
	"fmt"
	pseudo "math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type eligibilityDraw567 struct{ r *pseudo.Rand }

func (r eligibilityDraw567) NextInt(n int64) (int64, error) {
	if n <= 0 {
		return 0, fmt.Errorf("invalid draw range")
	}
	return r.r.Int63n(n), nil
}
func TestOrdinaryRandomEligibilityActual567(t *testing.T) {
	dir := os.Getenv("DNF_TEST_CATALOG_DIR")
	if dir == "" {
		t.Skip("requires local current compiled 56.7 source catalogs")
	}
	d, e := LoadDungeons(filepath.Join(dir, "quest-dungeons.json"), ordinaryRandomEligibilitySource567)
	if e != nil {
		t.Fatal(e)
	}
	g, e := LoadGameplay(filepath.Join(dir, "gameplay.json"), d.Source.Checksum)
	if e != nil {
		t.Fatal(e)
	}
	if len(g.DropCandidates) != 60662 || g.DropSources == nil || len(g.DropSources.Monsters) != 614 || len(g.DropSources.Independent) != 1140 || len(g.DropSources.World) != 200 {
		t.Fatal("actual fallback or authored pool mismatch")
	}
	bad := map[uint32]bool{401010093: true, 100354271: true, 100354261: true, 100354276: true, 100370000: true, 100380072: true, 401000099: true}
	has := map[uint32]bool{}
	for _, c := range g.DropCandidates {
		has[c.ID] = true
	}
	for id := range bad {
		if has[id] || g.Items[id].ID != id {
			t.Fatal("bad random eligibility or removed item definition", id)
		}
	}
	for _, id := range []uint32{10000, 100050797, 100050881, 116010273, 400210171} {
		if !has[id] {
			t.Fatal("legitimate old candidate lost", id)
		}
	}
	table, e := parseOrdinaryTables(g)
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range g.ordinaryPool(140, 0, false, table.windows) {
		if bad[r.ID] {
			t.Fatal("invalid ground candidate", r.ID)
		}
	}
	authored := ordinaryDropSourceItemIDs(g.DropSources)
	for _, id := range []uint32{1117, 3052} {
		if g.Items[id].ID != id || !has[id] && !authored[id] {
			t.Fatal("authored material lost", id)
		}
	}
	for _, id := range []uint32{3, 100003306} {
		var route Dungeon
		found := false
		for _, v := range d.Dungeons {
			if v.ID == id && v.MazeIndex == 0 && v.QuestID == 0 {
				route = v
				found = true
				break
			}
		}
		if !found {
			t.Fatal("missing actual route", id)
		}
		var monster Monster
		for _, room := range route.Rooms {
			for _, m := range room.Monsters {
				if monster.Template == 0 || m.Rank > monster.Rank && m.Rank <= 3 {
					monster = m
				}
			}
		}
		if monster.Template == 0 {
			t.Fatal("missing actual actor", id)
		}
		for seed := int64(0); seed < 32; seed++ {
			for _, diff := range []byte{0, 3, 4} {
				roll := func() ([]OrdinaryReward, error) {
					return g.RollMonsterRewardsInDungeonWithRandom(monster, diff, !route.ExcludeGoldDrop, route, eligibilityDraw567{pseudo.New(pseudo.NewSource(seed))})
				}
				a, e := roll()
				if e != nil {
					t.Fatal(e)
				}
				b, e := roll()
				if e != nil || !reflect.DeepEqual(a, b) {
					t.Fatal("native draw changed", id, seed, e)
				}
				for _, r := range a {
					if bad[r.Item] && !authored[r.Item] {
						t.Fatal("excluded fallback item appeared", id, r.Item)
					}
				}
			}
		}
		if id == 100003306 {
			for i := 0; i < 64; i++ {
				item, e := g.FreeClearCard(route)
				if e != nil {
					t.Fatal(e)
				}
				if item != 0 && !has[item] {
					t.Fatal("invalid free card candidate", item)
				}
			}
		}
	}
	t.Log("source-verified ordinary and free-card fallback eligibility, direct monster/world and independent pools retained")
}
