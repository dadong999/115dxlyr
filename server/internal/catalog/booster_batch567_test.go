package catalog

import (
	"dnflocal/internal/pvf"
	"os"
	"testing"
)

func TestBoosterBatchSource567(t *testing.T) {
	base := Item{ID: 1, Stackable: true, Kind: "[booster]", Source: Script{Cells: []pvf.Token{{Type: 3, Text: "[name]"}}}}
	tests := []struct {
		tag  string
		args []pvf.Token
		want uint32
		bad  bool
	}{
		{"", nil, 1500, false},
		{"[mulit open limit]", []pvf.Token{{Type: 0, Value: 500}}, 500, false},
		{"[mulit open limit]", []pvf.Token{{Type: 0, Value: 1}}, 1, false},
		{"[disable open at once]", nil, 1, false},
		{"[action type multi open]", []pvf.Token{{Type: 0, Value: 500}}, 0, true},
		{"[mulit open limit]", []pvf.Token{{Type: 0, Value: -1}}, 0, true},
	}
	for _, tc := range tests {
		a := base
		a.Source.Cells = append([]pvf.Token(nil), base.Source.Cells...)
		if tc.tag != "" {
			a.Source.Cells = append(a.Source.Cells, pvf.Token{Type: 3, Text: tc.tag})
			a.Source.Cells = append(a.Source.Cells, tc.args...)
		}
		n, e := BoosterBatchLimit567(a)
		if (e != nil) != tc.bad || n != tc.want {
			t.Fatal(tc.tag, n, e)
		}
	}
}
func TestBoosterBatchActualSource567(t *testing.T) {
	cache := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if cache == "" {
		t.Skip("requires actual CN567 PVF script cache")
	}
	a, e := pvf.OpenScriptCache(cache)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	a.SetPermanentItems(true)
	ticks, e := ImportUpgradeTicketCatalog(a)
	if e != nil {
		t.Fatal(e)
	}
	for id, want := range map[uint32]uint32{10407640: 1500, 10417785: 1, 490031305: 1} {
		item, ok := ticks.StackableDef(id)
		if !ok {
			t.Fatal(id)
		}
		n, e := BoosterBatchLimit567(item)
		if e != nil || n != want {
			t.Fatal(id, n, e)
		}
	}
}
