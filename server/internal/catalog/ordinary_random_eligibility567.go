package catalog

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const ordinaryRandomEligibilitySource567 = "3e524fac80d5c14ab0f81bf307249d3cfa99077db7d5c552681a4d7fb58170a7"

type ordinaryRandomEligibilityReport567 struct{ MissingGradeRarity, InternalGrade, Unlocalized int }

// The current CN catalog contains a full equipment registry for direct
// authored rewards, but its historical broad fallback pool also includes
// private/event test definitions. Do not turn a missing creation weight into
// a probability for these definitions. Do not touch the full item registry,
// explicitly authored monster/independent/world/smart pools, or any inventory.
func ordinaryRandomEligibility567(g *Gameplay, itemIndex string) (ordinaryRandomEligibilityReport567, error) {
	var report ordinaryRandomEligibilityReport567
	if g == nil || g.Source.Checksum != ordinaryRandomEligibilitySource567 {
		return report, nil
	}
	// The names used by the exact local item index are source-resolved, not a
	// heuristic on the authoring key in the PVF (normal equipment also has keys).
	// Use only an exact same-source index and its exact canonical item path.
	// Missing optional index leaves structural safeguards in effect; a present
	// wrong-source index is ignored, not allowed to exclude a different build.
	unresolved := map[uint32]string{}
	if itemIndex != "" {
		if _, e := os.Stat(itemIndex); e == nil {
			var err error
			unresolved, err = ordinaryUnlocalizedFallback567(itemIndex, g.Source.Checksum)
			if err != nil {
				return report, err
			}
		} else if !os.IsNotExist(e) {
			return report, e
		}
	}
	out := make([]DropCandidate, 0, len(g.DropCandidates))
	for _, c := range g.DropCandidates {
		if c.Stackable || c.Weight != 0 {
			out = append(out, c)
			continue
		}
		d, ok := g.Items[c.ID]
		if !ok || d.Stackable || d.ID != c.ID {
			out = append(out, c)
			continue
		}
		grade, gp, gv := ordinarySingleInt(d.Source.Cells, "[grade]")
		rarity, rp, rv := ordinarySingleInt(d.Source.Cells, "[rarity]")
		// TEMP stat-only magic stones lack both the authored rarity and grade;
		// their old importer fallback 0 is not an authored common rarity.
		if !gp || !rp || !gv || !rv {
			report.MissingGradeRarity++
			continue
		}
		// In this exact current source, grade-1 common high-level definitions
		// without creation weight are internal/arena/road markers or debug gear.
		// Ordinary low-level white gear (e.g. grade 1 / level 1) stays eligible.
		if grade == 1 && rarity == 0 && d.MinimumLevel >= 50 {
			report.InternalGrade++
			continue
		}
		if path, yes := unresolved[c.ID]; yes && strings.EqualFold(path, strings.ReplaceAll(d.Source.Path, "\\", "/")) {
			report.Unlocalized++
			continue
		}
		out = append(out, c)
	}
	g.DropCandidates = out
	return report, nil
}

func ordinaryUnlocalizedFallback567(name, source string) (map[uint32]string, error) {
	out := map[uint32]string{}
	abs, e := filepath.Abs(name)
	if e != nil {
		return out, e
	}
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "mode=ro"}
	db, e := sql.Open("sqlite", u.String())
	if e != nil {
		return out, e
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var actual string
	if e = db.QueryRow("SELECT value FROM meta WHERE key='source'").Scan(&actual); e != nil {
		return out, fmt.Errorf("ordinary drop index source: %w", e)
	}
	if actual != source {
		return out, nil
	}
	rows, e := db.Query("SELECT id,name,source FROM items WHERE stackable=0 AND (name GLOB 'name_[0-9]*' OR name GLOB 'chn_name_[0-9]*')")
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var id uint32
		var label, path string
		if e = rows.Scan(&id, &label, &path); e != nil {
			return out, e
		}
		if label != fmt.Sprintf("name_%d", id) && label != fmt.Sprintf("chn_name_%d", id) {
			continue
		}
		out[id] = strings.ReplaceAll(path, "\\", "/")
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	return out, nil
}
