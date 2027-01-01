package catalog

import (
	"database/sql"
	"dnflocal/internal/pvf"
	"path/filepath"
	"reflect"
	"testing"
)

func TestOrdinaryRandomEligibility567(t *testing.T) {
	item := func(id uint32, level, grade, rarity int32, path string, declared bool) Item {
		cells := []pvf.Token{}
		if declared {
			cells = []pvf.Token{{Type: 3, Text: "[grade]"}, {Type: 0, Value: grade}, {Type: 3, Text: "[rarity]"}, {Type: 0, Value: rarity}}
		}
		return Item{ID: id, MinimumLevel: level, Kind: "[weapon]", Source: Script{Path: path, Cells: cells}}
	}
	g := Gameplay{Source: pvf.ArchiveSnapshot{Checksum: ordinaryRandomEligibilitySource567}, Items: map[uint32]Item{10: item(10, 100, 0, 0, "missing.equ", false), 11: item(11, 100, 1, 0, "test.equ", true), 12: item(12, 100, 100, 0, "unlocalized.equ", true), 13: item(13, 100, 100, 0, "explicit.equ", true), 14: item(14, 1, 1, 0, "normal.equ", true), 15: item(15, 105, 108, 4, "legacy.equ", true), 16: item(16, 100, 100, 0, "different.equ", true)}, DropCandidates: []DropCandidate{{ID: 10}, {ID: 11}, {ID: 12}, {ID: 13, Weight: 25}, {ID: 14}, {ID: 15}, {ID: 16}, {ID: 17, Stackable: true, Weight: 10}}, DropSources: &OrdinaryDropSources{Monsters: map[uint32][]OrdinaryWeightedDrop{42: {{Item: 10, Weight: 20}, {Item: 12, Weight: 30}}}, World: map[int][]OrdinaryWeightedDrop{140: {{Item: 11, Weight: 1}}}}, SmartDropCandidates: map[uint8][]DropCandidate{140: {{ID: 10, Weight: 20}}}}
	orig := g.DropSources
	authored := append([]DropCandidate(nil), g.SmartDropCandidates[140]...)
	dir := t.TempDir()
	index := filepath.Join(dir, "items.db")
	db, e := sql.Open("sqlite", index)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(`CREATE TABLE meta(key TEXT,value TEXT);CREATE TABLE items(id INTEGER,name TEXT,source TEXT,stackable INTEGER);INSERT INTO meta VALUES('source',?);INSERT INTO items VALUES(12,'chn_name_12','unlocalized.equ',0),(13,'name_13','explicit.equ',0),(16,'name_16','wrong.equ',0);`, ordinaryRandomEligibilitySource567); e != nil {
		t.Fatal(e)
	}
	db.Close()
	report, e := ordinaryRandomEligibility567(&g, index)
	if e != nil {
		t.Fatal(e)
	}
	if report.MissingGradeRarity != 1 || report.InternalGrade != 1 || report.Unlocalized != 1 {
		t.Fatal(report)
	}
	var ids []uint32
	for _, r := range g.DropCandidates {
		ids = append(ids, r.ID)
	}
	if !reflect.DeepEqual(ids, []uint32{13, 14, 15, 16, 17}) || g.DropSources != orig || !reflect.DeepEqual(g.SmartDropCandidates[140], authored) || len(g.Items) != 7 {
		t.Fatal(ids)
	}
	// Unknown/other source stays untouched; stale source metadata cannot be
	// used to remove even an exact matching placeholder in another index.
	g.Source.Checksum = "another"
	before := append([]DropCandidate(nil), g.DropCandidates...)
	if _, e = ordinaryRandomEligibility567(&g, index); e != nil || !reflect.DeepEqual(before, g.DropCandidates) {
		t.Fatal(e)
	}
}
