package catalog

import (
	"os"
	"testing"

	"dnflocal/internal/pvf"
)

func TestExplorerCatalogFromStagedCache(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		t.Skip("requires staged 56.7.15 script cache")
	}
	a, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	cat, err := ImportExplorerCatalog(a)
	if err != nil {
		t.Fatal(err)
	}
	if cat.MaximumLevel != 50 || len(cat.Shops) == 0 {
		t.Fatalf("unexpected catalogs: max=%d shops=%d", cat.MaximumLevel, len(cat.Shops))
	}
	level, exp, err := cat.Project(0)
	if err != nil || level != 1 || exp != 0 {
		t.Fatalf("project zero = %d %d", level, exp)
	}
	if len(cat.Benefits) != int(cat.MaximumLevel) || cat.Costs[1] == 0 {
		t.Fatal("incomplete explorer benefits")
	}
	level, exp, err = cat.Project(1717115351166)
	if err != nil || level != 43 || exp != 90579313785 {
		t.Fatalf("wallet projection mismatch: level=%d exp=%d err=%v", level, exp, err)
	}
	if cat.ClearExperiencePercent(int(cat.MaximumLevel)) <= 0 {
		t.Fatal("missing top tier clear bonus")
	}
	col, err := ImportExplorerCollection(a)
	if err != nil {
		t.Fatal(err)
	}
	if !col.ConsumeItem || len(col.Books[0].Groups) == 0 || len(col.Books[1].Groups) == 0 {
		t.Fatalf("unexpected collection: consume=%v groups=%d/%d", col.ConsumeItem, len(col.Books[0].Groups), len(col.Books[1].Groups))
	}
	t.Logf("shops=%d book0=%d book1=%d maxClearBonus=%v", len(cat.Shops), len(col.Books[0].Groups), len(col.Books[1].Groups), cat.ClearExperiencePercent(int(cat.MaximumLevel)))
}
