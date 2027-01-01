package catalog

import (
	"crypto/rand"
	"dnflocal/internal/pvf"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// Cn115EquipmentQuality / EquipmentQualityCn115 native reference. The
// 56.7 source still defines these exact normal and fixed quality actions;
// its C81 wire envelope must be accepted separately on the current client.
type KaleidoRule567 struct {
	ID                  uint32
	Source              Script
	Min, Max            int
	MinimumLevel        uint32
	Mythology, Standard bool
	CooldownMS          uint32
	CooldownGroup       uint32
	Expires             time.Time
}

func ParseKaleido567(id uint32, s Script) (KaleidoRule567, error) {
	r := KaleidoRule567{ID: id, Source: s, Max: 100}
	kind := section(s.Cells, "[stackable type]")
	if id == 0 || len(kind) != 2 || kind[0].Type != 6 || kind[1].Type != 0 || kind[1].Value != 0 || (kind[0].Text != "[etc]" && kind[0].Text != "[gold kaleido]") {
		return r, fmt.Errorf("not a quality adjustment material")
	}
	action := section(s.Cells, "[action type]")
	switch {
	case len(action) == 3 && action[0].Type == 6 && action[0].Text == "[fixed probability kaleido]" && action[1].Type == 0 && action[2].Type == 0 && action[1].Value >= 0 && action[2].Value >= action[1].Value && action[2].Value <= 100:
		r.Min, r.Max = int(action[1].Value), int(action[2].Value)
	case kind[0].Text == "[gold kaleido]" && len(action) == 0:
		r.Min, r.Max = 100, 100
	case len(action) == 1 && action[0].Type == 6 && action[0].Text == "[mythology kaleido]":
		r.Mythology = true
	case len(action) == 1 && action[0].Type == 6 && action[0].Text == "[kaleido]" || len(action) == 0 && (id == 15 || id == 897):
		r.Standard = true
	default:
		return r, fmt.Errorf("unsupported quality adjustment action")
	}
	for tag, dst := range map[string]*uint32{"[minimum level]": &r.MinimumLevel, "[cool time]": &r.CooldownMS, "[cooltime group]": &r.CooldownGroup} {
		v, p, ok := ordinarySingleInt(s.Cells, tag)
		if p && (!ok || v < 0 || v > 2147483647) {
			return r, fmt.Errorf("invalid quality rule %s", tag)
		}
		*dst = uint32(v)
	}
	for _, tag := range []string{"[usable period]", "[daily delete item]", "[weekly delete item]", "[possible events]", "[event id]", "[total usable count]", "[maximum level]", "[possible job and grow type]", "[impossible job and grow type]"} {
		if len(section(s.Cells, tag)) > 0 {
			return r, fmt.Errorf("unsupported quality requirement %s", tag)
		}
	}
	for _, t := range section(s.Cells, "[impossible contents]") {
		if t.Type != 6 || t.Text != "gift" {
			return r, fmt.Errorf("unsupported quality restriction")
		}
	}
	if cost := section(s.Cells, "[need material]"); len(cost) > 0 {
		if id != 15 || len(cost) != 2 || cost[0].Type != 0 || cost[0].Value != 10015553 || cost[1].Type != 0 || cost[1].Value != 4 {
			return r, fmt.Errorf("unsupported quality material requirement")
		}
	} // exact ordinary box vendor price; use consumes the owned box only
	if x := section(s.Cells, "[expiration date]"); len(x) > 0 {
		if len(x) != 1 || x[0].Type != 6 {
			return r, fmt.Errorf("invalid expiry")
		}
		v, e := time.ParseInLocation("2006-01-02 15:04:05", x[0].Text, time.FixedZone("China", 8*3600))
		if e != nil {
			return r, e
		}
		r.Expires = v
	}
	return r, nil
}

// The four direct-use master epic boxes predate level 115. Only their
// old level and rarity filters need extending, never an outer booster.
func (r KaleidoRule567) supportsMaster115(def Item, rarity int64) bool {
	if r.Min != 100 || r.Max != 100 || def.MinimumLevel != 115 || (rarity != 4 && rarity != 8) {
		return false
	}
	switch r.ID {
	case 10150863, 490025325, 490031481, 490036772:
		return true
	}
	return false
}

func (r KaleidoRule567) RequireTarget(def Item, job string, level byte) error {
	if def.Stackable || len(def.Source.Cells) == 0 || !ordinaryUpgradeType567(def.Kind) {
		return fmt.Errorf("quality target must be ordinary equipment")
	}
	if uint32(level) < r.MinimumLevel {
		return fmt.Errorf("quality material level requirement")
	}
	jobs := section(r.Source.Cells, "[usable job]")
	if len(jobs) > 0 {
		allowed := false
		for _, t := range jobs {
			if t.Type != 6 {
				return fmt.Errorf("invalid quality material jobs")
			}
			if t.Text == "[all]" || t.Text == job {
				allowed = true
			}
		}
		if !allowed {
			return fmt.Errorf("quality material profession restriction")
		}
	}
	for _, t := range section(def.Source.Cells, "[impossible contents]") {
		if t.Type == 6 && (strings.Contains(strings.ToLower(t.Text), "kaleido") || strings.EqualFold(t.Text, "reset item attr")) {
			return fmt.Errorf("quality adjustment prohibited by target source")
		}
	}
	if kinds := section(r.Source.Cells, "[usable equip type]"); len(kinds) > 0 {
		ok := false
		for _, t := range kinds {
			if t.Type != 6 {
				return fmt.Errorf("invalid quality equipment types")
			}
			if t.Text == def.Kind {
				ok = true
			}
		}
		if !ok {
			return fmt.Errorf("quality material does not support target type")
		}
	}
	rarity, present, valid := ordinarySingleInt(def.Source.Cells, "[rarity]")
	if !present || !valid || rarity < 0 || rarity > 8 {
		return fmt.Errorf("unverified target rarity")
	}
	master115 := r.supportsMaster115(def, rarity)
	for _, tag := range []string{"[check usable itemlevel]", "[mod attr available level]"} {
		v := section(r.Source.Cells, tag)
		if len(v) == 0 {
			continue
		}
		if len(v) != 2 || v[0].Type != 0 || v[1].Type != 0 || v[0].Value < 0 || v[1].Value < v[0].Value {
			return fmt.Errorf("invalid quality material level bounds")
		}
		if master115 && tag == "[mod attr available level]" {
			continue
		}
		if def.MinimumLevel < v[0].Value || def.MinimumLevel > v[1].Value {
			return fmt.Errorf("quality material target level restriction")
		}
	}
	if r.Mythology && rarity != 7 {
		return fmt.Errorf("mythology quality material requires mythology equipment")
	}
	for _, tag := range []string{"[unused rarity]", "[unable use rarity]"} {
		for _, t := range section(r.Source.Cells, tag) {
			if t.Type != 0 {
				return fmt.Errorf("unsupported quality rarity rule")
			}
			if int64(t.Value) == rarity && !(master115 && tag == "[unused rarity]") {
				return fmt.Errorf("quality material forbids target rarity")
			}
		}
	}
	return nil
}

const MaxSuperiorQualitySeed567 uint32 = 999999998

func QualityPercent567(seed uint32) int {
	switch seed {
	case 999999998:
		return 100
	case 999999995:
		return 95
	case 999999999:
		return 79
	case 999999996:
		return 59
	case 999999993:
		return 39
	}
	if seed >= 999999894 && seed <= 999999992 {
		return int(seed - 999999893)
	}
	seed = seed*1103515245 + 12345
	r := (seed >> 16) & 0x7ff
	seed = seed*1103515245 + 12345
	r = (r << 10) ^ ((seed >> 16) & 0x3ff)
	seed = seed*1103515245 + 12345
	r = (r << 10) ^ ((seed >> 16) & 0x3ff)
	return int((r & 0x7fffffff) % 100)
}
func RollQualitySeed567(lo, hi int, old uint32, draw func(int) (int, error)) (uint32, error) {
	if lo < 0 || hi < lo || hi > 100 {
		return 0, fmt.Errorf("invalid quality range")
	}
	if lo == 100 {
		return MaxSuperiorQualitySeed567, nil
	}
	if draw == nil {
		draw = func(n int) (int, error) {
			v, e := rand.Int(rand.Reader, big.NewInt(int64(n)))
			if e != nil {
				return 0, e
			}
			return int(v.Int64()), nil
		}
	}
	sample := func(n int) (int, error) {
		v, e := draw(n)
		if e != nil || v < 0 || v >= n {
			return 0, fmt.Errorf("invalid quality draw")
		}
		return v, nil
	}
	target := lo
	if lo != hi {
		v, e := sample(hi - lo + 1)
		if e != nil {
			return 0, e
		}
		target += v
		if target == QualityPercent567(old) {
			v, e = sample(hi - lo + 1)
			if e != nil {
				return 0, e
			}
			target = lo + v
		}
	}
	if target == 100 {
		return MaxSuperiorQualitySeed567, nil
	}
	start, e := sample(999999800)
	if e != nil {
		return 0, e
	}
	for i := 0; i < 10000; i++ {
		v := uint32((start+i)%999999800 + 1)
		if v != old && QualityPercent567(v) == target {
			return v, nil
		}
	}
	return 0, fmt.Errorf("no valid quality seed for selected grade")
}

// Ensure the import remains linked to the source token type when deriving
// rules from explicit PVF rows; no name-based fallbacks.
var _ pvf.Token
