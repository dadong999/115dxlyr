package catalog

import (
	"dnflocal/internal/pvf"
	"os"
	"testing"
)

func TestNativeWornAwakening567AllPVFTemplates(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		t.Skip("set DNF_TEST_SCRIPT_CACHE")
	}
	cache, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	lookup, err := NewPVFEquipmentLookup(cache)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := LoadEquipmentAwaken567()
	if err != nil {
		t.Fatal(err)
	}
	ordinary := map[string]uint16{
		"[weapon]": 12, "[coat]": 14, "[shoulder]": 15,
		"[pants]": 16, "[shoes]": 17, "[waist]": 18,
		"[amulet]": 19, "[wrist]": 20, "[ring]": 21,
		"[support]": 22, "[magic stone]": 23, "[earring]": 25,
	}
	kinds := map[string]int{}
	for id := range rules.byItem {
		def, ok := lookup.Item(id)
		if !ok || def.ID != id {
			t.Fatalf("PVF awakening template %d not found", id)
		}
		kinds[def.Kind]++
		for slot := uint16(0); slot < 51; slot++ {
			want := false
			if def.Kind == "[primer]" {
				want = OathSlotFits(def, slot, 115)
			} else if s, ok := ordinary[def.Kind]; ok {
				want = slot == s
			} else {
				t.Fatalf("unexpected awakening kind %s: %d", def.Kind, id)
			}
			for _, level := range []byte{1, 2, 3, 4, 255} {
				if got := WornAwakeningAllowed567(def, slot, level); got != (want && level <= rules.Maximum) {
					t.Fatalf("template %d slot %d level %d: want %v got %v", id, slot, level, want && level <= rules.Maximum, got)
				}
			}
		}
	}
	epic, ok := lookup.Item(100401606)
	if !ok {
		t.Fatal("missing real epic primer")
	}
	oldPrimeval, ok := lookup.Item(100401607)
	if !ok {
		t.Fatal("missing real primeval primer")
	}
	for slot := uint16(38); slot <= 48; slot++ {
		if !WornAwakeningAllowed567(epic, slot, 3) || WornAwakeningAllowed567(oldPrimeval, slot, 1) {
			t.Fatalf("primer qualification mismatch at slot %d", slot)
		}
	}
	t.Logf("all %d authored PVF templates, kinds=%v", len(rules.byItem), kinds)
}
