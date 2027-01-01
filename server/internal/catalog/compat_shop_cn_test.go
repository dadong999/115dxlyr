package catalog

import (
	"os"
	"testing"

	"dnflocal/internal/pvf"
)

func openCompatCache(t *testing.T) *pvf.Archive {
	t.Helper()
	cache := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if cache == "" {
		t.Skip("DNF_TEST_SCRIPT_CACHE not set")
	}
	a, err := pvf.OpenScriptCache(cache)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

func TestImportCubeContractCatalogRealCache(t *testing.T) {
	a := openCompatCache(t)
	cat, err := ImportCubeContractCatalog(a)
	if err != nil {
		t.Fatal(err)
	}
	if cat.SelectionCooldownMs != 15000 || cat.DungeonChanges != 1 {
		t.Fatalf("cooldown/changes %d %d", cat.SelectionCooldownMs, cat.DungeonChanges)
	}
	if len(cat.Choices) == 0 || len(cat.Choices) > 510 {
		t.Fatalf("choices %d", len(cat.Choices))
	}
	for _, ch := range cat.Choices {
		if ch.Count == 0 || ch.IntervalMs <= 0 || ch.DurationMs <= 0 {
			t.Fatalf("invalid choice %+v", ch)
		}
		if got, ok := cat.Find(ch.Material); !ok || got != ch {
			t.Fatalf("Find(%d) mismatch", ch.Material)
		}
	}
	t.Logf("cube choices=%d first=%+v", len(cat.Choices), cat.Choices[0])
}

func TestImportNpcFavorCatalogRealCache(t *testing.T) {
	a := openCompatCache(t)
	cat, err := ImportNpcFavorCatalog(a)
	if err != nil {
		t.Fatal(err)
	}
	if cat.MinimumLevel != 20 || cat.DailyLimit != 5 {
		t.Fatalf("bounds level=%d daily=%d", cat.MinimumLevel, cat.DailyLimit)
	}
	if len(cat.Leaders) == 0 || len(cat.Colors) == 0 {
		t.Fatalf("leaders=%d colors=%d", len(cat.Leaders), len(cat.Colors))
	}
	if g, ok := cat.Quote(1, 3037); !ok || g.Count != 100 || g.Min != 100 || g.Max != 300 {
		t.Fatalf("common quote %+v %v", g, ok)
	}
	if g, ok := cat.Quote(1, 10310267); !ok || g.Min != 5000 || g.Max != 7000 {
		t.Fatalf("extra quote %+v %v", g, ok)
	}
	npc, ok := cat.Find(1)
	if !ok || len(npc.Thresholds) == 0 || npc.Maximum() != 40000 {
		t.Fatalf("find npc %+v %v", npc, ok)
	}
	t.Logf("favor leaders=%d colors=%d common=%d extra=%d", len(cat.Leaders), len(cat.Colors), len(cat.common), len(cat.extra))
}
