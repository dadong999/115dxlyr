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
	if cat.MaxLevel != 50 || len(cat.Shops) == 0 {
		t.Fatalf("unexpected catalogs: max=%d shops=%d", cat.MaxLevel, len(cat.Shops))
	}
	level, exp := cat.Project(0)
	if level != 1 || exp != 0 {
		t.Fatalf("project zero = %d %d", level, exp)
	}
	if cat.RequiredCharacterExperience(2) == 0 {
		t.Fatal("missing level 2 requirement")
	}
	col, err := ImportExplorerCollection(a)
	if err != nil {
		t.Fatal(err)
	}
	if !col.ConsumeItem || len(col.Books[0].Groups) == 0 || len(col.Books[1].Groups) == 0 {
		t.Fatalf("unexpected collection: consume=%v groups=%d/%d", col.ConsumeItem, len(col.Books[0].Groups), len(col.Books[1].Groups))
	}
	t.Logf("shops=%d book0=%d book1=%d lvl2xp=%d", len(cat.Shops), len(col.Books[0].Groups), len(col.Books[1].Groups), cat.RequiredCharacterExperience(2))
}
