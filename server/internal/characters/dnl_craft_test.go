package characters

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"dnflocal/internal/catalog"
)

func TestDnlCraftMaterialLimitRollsBackAndKeepsLuckyBonus(t *testing.T) {
	s, role := boosterStore(t)
	ctx := t.Context()
	recipe, ok := catalog.DnlRecipeByNo(109)
	if !ok || recipe.Category != 1 || len(recipe.Materials) != 1 || len(recipe.Results) != 1 {
		t.Fatal("missing home recipe")
	}
	cost, output := recipe.Materials[0], recipe.Results[0]
	if _, err := s.DnlMaterialBagAdd(ctx, cost.Item, cost.Count*2); err != nil {
		t.Fatal(err)
	}
	limit := catalog.DnlMaterialMaxStack(output.Item)
	if _, err := s.DnlMaterialBagAdd(ctx, output.Item, limit-output.Count); err != nil {
		t.Fatal(err)
	}
	craft := func(n uint32, lucky bool) (uint32, bool, error) {
		return s.CraftDnlOnce(ctx, role, "session:1", recipe.No, n, lucky, nil)
	}
	if _, _, err := craft(1, true); !errors.Is(err, ErrDisjointBagFull) {
		t.Fatalf("expected material stack overflow, got %v", err)
	}
	bag, err := s.DnlMaterialBag(ctx)
	if err != nil || bag[cost.Item] != cost.Count*2 || bag[output.Item] != limit-output.Count {
		t.Fatalf("failed craft changed bag: %v %v", bag, err)
	}
	if _, err = s.DnlMaterialBagRemove(ctx, output.Item, output.Count); err != nil {
		t.Fatal(err)
	}
	if bonus, replayed, err := craft(1, true); err != nil || replayed || bonus != output.Count {
		t.Fatalf("craft %d %v %v", bonus, replayed, err)
	}
	if bonus, replayed, err := craft(1, false); err != nil || !replayed || bonus != output.Count {
		t.Fatalf("replay %d %v %v", bonus, replayed, err)
	}
	if _, _, err := craft(2, false); err == nil {
		t.Fatal("reused sequence with different quantity")
	}
	bag, err = s.DnlMaterialBag(ctx)
	if err != nil || bag[cost.Item] != cost.Count || bag[output.Item] != limit {
		t.Fatalf("retry changed bag: %v %v", bag, err)
	}
}

// gameplay.json only indexes a subset of the items. Exercise every recipe
// against the read-only 56.7.15 template index and an isolated character.
func TestDnlCraftIndexedRecipes567(t *testing.T) {
	base := os.Getenv("DNF_TEST_567_BASE")
	if base == "" {
		t.Skip("requires 56.7.15 item index")
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(base, "items.db"))+"?mode=ro&immutable=1")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, role := boosterStore(t)
	ctx := t.Context()
	lookup := func(id uint32) (string, bool, uint32, bool) {
		def, err := catalog.IndexedAdminItem(ctx, db, id)
		return def.Kind, def.Stackable, def.StackLimit, err == nil
	}
	recipes := catalog.DnlRecipes()
	if len(recipes) == 0 {
		t.Fatal("empty home catalog")
	}
	for _, r := range recipes {
		for _, m := range r.Materials {
			if _, err = s.DnlMaterialBagAdd(ctx, m.Item, m.Count); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err = s.CraftDnlOnce(ctx, role, fmt.Sprint(r.No), r.No, 1, false, lookup); err != nil {
			t.Fatalf("recipe %d: %v", r.No, err)
		}
		for _, g := range r.Results {
			if r.Category == 1 {
				n, e := s.DnlMaterialBagRemove(ctx, g.Item, g.Count)
				if e != nil || n != g.Count {
					t.Fatalf("recipe %d, material %d: %d %v", r.No, g.Item, n, e)
				}
				continue
			}
			var slot uint16
			var qty uint32
			err = s.db.QueryRowContext(ctx, "SELECT slot,quantity FROM stackable_items WHERE character_id=? AND template=?", role, g.Item).Scan(&slot, &qty)
			kind, _, _, _ := lookup(g.Item)
			lo, hi, ok := StackableSlotRange(kind)
			if err != nil || !ok || slot < lo || slot > hi || qty != g.Count {
				t.Fatalf("recipe %d, item %d: slot %d qty %d err %v", r.No, g.Item, slot, qty, err)
			}
			if _, err = s.ConsumeStackableCount(ctx, role, slot, g.Item, qty); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("validated %d home recipes", len(recipes))
}
