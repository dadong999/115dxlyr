package catalog

import "testing"

func TestAchievement115Catalog(t *testing.T) {
	if got := Achievement115Count(); got != 767 {
		t.Fatalf("entries=%d want 767", got)
	}
	first, ok := Achievement115ByID(4)
	if !ok || first != (Achievement115{ID: 4, Category: 100, Group: 1100, Threshold: 10, Points: 50}) {
		t.Fatalf("id 4 = %+v ok=%v", first, ok)
	}
	last, ok := Achievement115ByID(545066)
	if !ok || last != (Achievement115{ID: 545066, Category: 500, Group: 545066, Threshold: 5, Points: 100}) {
		t.Fatalf("id 545066 = %+v ok=%v", last, ok)
	}
	if _, ok := Achievement115ByID(1); ok {
		t.Fatal("unknown id 1 must not resolve")
	}
	entries := Achievement115Entries()
	if len(entries) != 767 {
		t.Fatalf("entries len=%d", len(entries))
	}
	seen := map[int]bool{}
	for i, e := range entries {
		if seen[e.ID] {
			t.Fatalf("duplicate id %d", e.ID)
		}
		seen[e.ID] = true
		if i > 0 && entries[i-1].ID > e.ID {
			t.Fatalf("not sorted at %d: %d > %d", i, entries[i-1].ID, e.ID)
		}
		if e.Category != 100 && e.Category != 200 && e.Category != 300 && e.Category != 400 && e.Category != 500 {
			t.Fatalf("id %d category=%d", e.ID, e.Category)
		}
	}
}
