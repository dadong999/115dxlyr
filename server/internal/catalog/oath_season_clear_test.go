package catalog

import (
	"os"
	"testing"

	"dnflocal/internal/pvf"
)

func TestOathSeasonDungeonCategoriesFromStagedCache(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		t.Skip("requires staged 56.7.15 script cache")
	}
	a, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	season, err := LoadOathSeason567(a)
	if err != nil {
		t.Fatal(err)
	}
	normal, ok := season.FindDungeon(100004144)
	if !ok || normal.Type != "normal dungeon" || normal.CsOnly || normal.PenaltyRule != 3 {
		t.Fatalf("dungeon 100004144 = %+v ok=%v", normal, ok)
	}
	if normal.ExperienceFor(0) != 2 || normal.ExperienceFor(4) != 10 {
		t.Fatalf("dungeon 100004144 exp = %d/%d", normal.ExperienceFor(0), normal.ExperienceFor(4))
	}
	higher, ok := season.FindDungeon(100004134)
	if !ok || higher.Type != "higher dungeon" || higher.PenaltyRule != 2 || higher.ExperienceFor(0) != 4080 {
		t.Fatalf("dungeon 100004134 = %+v ok=%v", higher, ok)
	}
	if _, ok := season.FindDungeon(100005106); ok {
		t.Fatal("cs only dungeon leaked into normal dungeon map")
	}
	cs, ok := season.FindExpItemCategory(100005106, false)
	if !ok || !cs.CsOnly || cs.ExperienceFor(0) != 1 || cs.ExperienceFor(4) != 10000 {
		t.Fatalf("cs exp item category = %+v ok=%v", cs, ok)
	}
	raid, ok := season.FindRaidArea(14)
	if !ok || raid.Type != "raid" || raid.PenaltyRule != 1 || raid.ExperienceFor(0) != 11290 || raid.ExperienceFor(2) != 3890 {
		t.Fatalf("raid area 14 = %+v ok=%v", raid, ok)
	}
	legion, ok := season.FindRaidArea(106)
	if !ok || legion.Type != "legion" || legion.PenaltyRule != 2 || legion.ExperienceFor(1) != 900 {
		t.Fatalf("legion 106 = %+v ok=%v", legion, ok)
	}
	if season.CategorySourceType("normal dungeon") != 1 || season.CategorySourceType("higher dungeon") != 2 ||
		season.CategorySourceType("legion") != 3 || season.CategorySourceType("raid") != 4 ||
		season.CategorySourceType("oath") != 5 || season.CategorySourceType("etc") != 6 || season.CategorySourceType("bad") != 0 {
		t.Fatal("category source type mapping mismatch")
	}
	// 115 级、名望 300000:高级副本规则 2 落在 256801-321000 => 50%。
	if got := season.PenaltyRatio(115, 300000, 2); got != 50 {
		t.Fatalf("penalty rule 2 ratio = %d, want 50", got)
	}
	// 同一等级规则 3:280897-345408 => 50%;超过最后档走默认 1%。
	if got := season.PenaltyRatio(115, 300000, 3); got != 50 {
		t.Fatalf("penalty rule 3 ratio = %d, want 50", got)
	}
	if got := season.PenaltyRatio(115, 400000, 3); got != 1 {
		t.Fatalf("penalty rule 3 default ratio = %d, want 1", got)
	}
	// 1-79 级规则 3:9999993-9999994 => 20%。
	if got := season.PenaltyRatio(50, 9999993, 3); got != 20 {
		t.Fatalf("low level penalty ratio = %d, want 20", got)
	}
	if got := season.PenaltyRatio(115, 0, 0); got != 100 {
		t.Fatalf("rule 0 ratio = %d, want 100", got)
	}
	if got := season.PenaltyRatio(121, 0, 1); got != 100 {
		t.Fatalf("out of range level ratio = %d, want 100", got)
	}
}
