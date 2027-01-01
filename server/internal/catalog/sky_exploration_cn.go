package catalog

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"dnflocal/internal/pvf"
)

// 56.7.15 CN 115 天界探索目录 (C# PvfSkyExplorationCatalog).
const (
	skyExplorationTable  = "contents/system/skyofthousandseasexploration/skyofthousandseasexploration.ctp"
	skyDefaultMailSender = "绯焰之艾莉娅"
)

type SkyRoute struct {
	Index              byte
	DurationSeconds    int
	NeedMaterialItemID uint32
	NeedMaterialCount  uint32
	TicketItemID       uint32
	TicketCount        uint32
	WeeklyFreeCount    byte
	RewardBoosterID    uint32
	RewardGroups       []SkyRewardGroup
	MailSender         string
}

type SkyExplorationCatalog struct {
	RequiredFame       int
	AccelMaterialID    uint32
	AccelMaterialCount uint32
	AccelReduceSeconds int
	Routes             map[byte]SkyRoute
}

func ImportSkyExplorationCatalog(a *pvf.Archive, stackables *UpgradeTicketCatalog) (*SkyExplorationCatalog, error) {
	if a == nil {
		return nil, fmt.Errorf("sky exploration catalog requires a script source")
	}
	table, err := a.CachedCompiledTable(skyExplorationTable)
	if err != nil {
		return nil, err
	}
	out := &SkyExplorationCatalog{Routes: map[byte]SkyRoute{}}
	for _, r := range table.Records {
		if r.Parent == -1 && r.Name == "[required fame value]" && len(r.Cells) >= 1 {
			out.RequiredFame = int(r.Cells[0].Number)
		}
	}
	if out.RequiredFame < 0 {
		out.RequiredFame = 0
	}
	accel, ok := findRootRecord(table, "[time acceleration]")
	if !ok {
		return nil, fmt.Errorf("sky exploration: missing [time acceleration]")
	}
	item, count, ok := readItemPair(table, accel.Index, "[need material]")
	if !ok || item == 0 || count == 0 {
		return nil, fmt.Errorf("sky exploration: invalid [time acceleration] material")
	}
	reduceText, ok := readTextCell(table, accel.Index, "[reduce time]")
	if !ok {
		return nil, fmt.Errorf("sky exploration: missing [reduce time]")
	}
	reduce, err := ParseSkyDurationSeconds(reduceText)
	if err != nil {
		return nil, err
	}
	out.AccelMaterialID, out.AccelMaterialCount, out.AccelReduceSeconds = item, count, reduce
	for _, info := range table.Records {
		if info.Parent != -1 || info.Name != "[exploration info]" {
			continue
		}
		idx, ok := readIntCell(table, info.Index, "[index]")
		if !ok || idx < 0 || idx >= 5 {
			return nil, fmt.Errorf("sky exploration: route index out of range")
		}
		durText, ok := readTextCell(table, info.Index, "[duration]")
		if !ok {
			return nil, fmt.Errorf("sky exploration: route %d missing [duration]", idx)
		}
		duration, err := ParseSkyDurationSeconds(durText)
		if err != nil {
			return nil, err
		}
		needItem, needCount, _ := readItemPair(table, info.Index, "[need material]")
		ticketItem, ticketCount, _ := readItemPair(table, info.Index, "[ticket]")
		freeCount := 0
		if v, ok := readIntCell(table, info.Index, "[weekly free count]"); ok {
			freeCount = v
		}
		if freeCount < 0 {
			freeCount = 0
		}
		if freeCount > 255 {
			freeCount = 255
		}
		booster, ok := readIntCell(table, info.Index, "[reward item index]")
		if !ok || booster <= 0 {
			return nil, fmt.Errorf("sky exploration: route %d missing reward booster", idx)
		}
		if stackables == nil {
			return nil, fmt.Errorf("sky exploration: reward stackable catalog unavailable")
		}
		box, ok := stackables.StackableDef(uint32(booster))
		if !ok {
			return nil, fmt.Errorf("sky exploration: missing reward booster item %d", booster)
		}
		groups, err := skyBoosterGroups(box.Source)
		if err != nil {
			return nil, fmt.Errorf("sky exploration: booster %d: %w", booster, err)
		}
		route := SkyRoute{
			Index:              byte(idx),
			DurationSeconds:    duration,
			NeedMaterialItemID: needItem,
			NeedMaterialCount:  needCount,
			TicketItemID:       ticketItem,
			TicketCount:        ticketCount,
			WeeklyFreeCount:    byte(freeCount),
			RewardBoosterID:    uint32(booster),
			RewardGroups:       groups,
			MailSender:         skyDefaultMailSender,
		}
		if _, dup := out.Routes[route.Index]; dup {
			return nil, fmt.Errorf("sky exploration: duplicate route %d", route.Index)
		}
		if route.DurationSeconds <= 0 || len(route.RewardGroups) == 0 {
			return nil, fmt.Errorf("sky exploration: invalid route %d", route.Index)
		}
		out.Routes[route.Index] = route
	}
	if len(out.Routes) == 0 {
		return nil, fmt.Errorf("sky exploration: no routes")
	}
	return out, nil
}

// ParseSkyDurationSeconds parses HH:MM:SS as used by the CTP duration cells.
func ParseSkyDurationSeconds(text string) (int, error) {
	parts := strings.Split(strings.TrimSpace(text), ":")
	if len(parts) != 3 {
		return 0, fmt.Errorf("sky exploration: invalid duration %q", text)
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	s, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || h < 0 || m < 0 || m >= 60 || s < 0 || s >= 60 {
		return 0, fmt.Errorf("sky exploration: invalid duration %q", text)
	}
	total := h*3600 + m*60 + s
	if total <= 0 {
		return 0, fmt.Errorf("sky exploration: non-positive duration %q", text)
	}
	return total, nil
}

// SkyRewardGroup is one [etc] pool inside [booster info]: Draws independent
// weighted picks (C# PvfBoosterTable.Group).
type SkyRewardGroup struct {
	Draws   int
	Entries []BoosterEntry
}

// RollSkyRewards performs Draws weighted picks per reward group (C# RollRewards).
func RollSkyRewards(route SkyRoute, rng *rand.Rand) [][2]uint32 {
	var out [][2]uint32
	index := map[uint32]int{}
	for _, group := range route.RewardGroups {
		for n := 0; n < max(1, group.Draws); n++ {
			total := totalWeight(group.Entries)
			var draw int
			if rng != nil {
				draw = rng.Intn(total)
			} else {
				draw = rand.Intn(total)
			}
			acc := 0
			for _, c := range group.Entries {
				acc += int(c.Weight)
				if draw >= acc {
					continue
				}
				if c.Template != 0 && c.Count != 0 {
					if pos, seen := index[c.Template]; seen {
						out[pos][1] += c.Count
					} else {
						index[c.Template] = len(out)
						out = append(out, [2]uint32{c.Template, c.Count})
					}
				}
				break
			}
		}
	}
	return out
}

func totalWeight(group []BoosterEntry) int {
	total := 0
	for _, c := range group {
		total += int(c.Weight)
	}
	if total <= 0 {
		return 1
	}
	return total
}

// SkyWeekKey mirrors Cn115Season.WeekKey: DNF weeks reset Thursday 06:00 UTC+8.
func SkyWeekKey(unix int64) string {
	zone := time.FixedZone("UTC+8", 8*3600)
	t := time.Unix(unix, 0).In(zone).Add(-6 * time.Hour)
	// Go weekday: Sunday=0..Saturday=6; Thursday=4.
	wd := int(t.Weekday())
	back := (wd - 4 + 7) % 7
	d := t.AddDate(0, 0, -back)
	return fmt.Sprintf("%04d-%02d-%02d", d.Year(), int(d.Month()), d.Day())
}

func findRootRecord(t pvf.CompiledTable, name string) (pvf.CompiledRecord, bool) {
	for _, r := range t.Records {
		if r.Parent == -1 && r.Name == name {
			return r, true
		}
	}
	return pvf.CompiledRecord{}, false
}

func childRecord(t pvf.CompiledTable, parent int, name string) (pvf.CompiledRecord, bool) {
	for _, r := range t.Records {
		if r.Parent == parent && r.Name == name {
			return r, true
		}
	}
	return pvf.CompiledRecord{}, false
}

func readIntCell(t pvf.CompiledTable, parent int, name string) (int, bool) {
	r, ok := childRecord(t, parent, name)
	if !ok || len(r.Cells) == 0 {
		return 0, false
	}
	return int(r.Cells[0].Number), true
}

func readTextCell(t pvf.CompiledTable, parent int, name string) (string, bool) {
	r, ok := childRecord(t, parent, name)
	if !ok || len(r.Cells) == 0 || r.Cells[0].Text == "" {
		return "", false
	}
	return r.Cells[0].Text, true
}

func readItemPair(t pvf.CompiledTable, parent int, name string) (uint32, uint32, bool) {
	r, ok := childRecord(t, parent, name)
	if !ok || len(r.Cells) < 2 {
		return 0, 0, false
	}
	a, b := r.Cells[0].Number, r.Cells[1].Number
	if a <= 0 || b <= 0 {
		return 0, 0, false
	}
	return uint32(a), uint32(b), true
}

// skyBoosterGroups is a lenient [booster info] reader matching C#
// PvfBoosterTable.Read(..., allowEmpty: true): labels outside [booster info]
// (e.g. [field image]) are ignored instead of rejected.
func skyBoosterGroups(s Script) ([]SkyRewardGroup, error) {
	var groups []SkyRewardGroup
	inside := false
	for i := 0; i < len(s.Cells); i++ {
		c := s.Cells[i]
		if c.Type != 3 {
			continue
		}
		name := c.Text
		if name == "[booster info]" {
			inside = true
			continue
		}
		if name == "[/booster info]" {
			inside = false
			continue
		}
		if !inside {
			continue
		}
		switch name {
		case "[etc]", "[cera]", "[stackable]", "[equipment]", "[creature]", "[booster]", "[booster random]", "[booster item crafting]", "[cera booster]":
			closing := "[/" + name[1:]
			j := i + 1
			for j < len(s.Cells) && !(s.Cells[j].Type == 3 && s.Cells[j].Text == closing) {
				j++
			}
			if j >= len(s.Cells) {
				return nil, fmt.Errorf("unclosed booster group %s", name)
			}
			group, err := parseSkyWeightedGroup(s.Cells[i+1 : j])
			if err != nil {
				return nil, err
			}
			groups = append(groups, group)
			i = j
		}
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("empty booster info")
	}
	return groups, nil
}

// parseSkyWeightedGroup reads a [etc] pool: optional leading draw count when
// the cell count is 1 mod 3, then (item, weight, count) triples. Negative item
// (-1) is an empty slot; weight 0 is skipped (C# PvfBoosterTable allowEmpty).
func parseSkyWeightedGroup(v []pvf.Token) (SkyRewardGroup, error) {
	for _, c := range v {
		if c.Type != 0 {
			return SkyRewardGroup{}, fmt.Errorf("non-integer booster row")
		}
	}
	draws := 1
	offset := 0
	if len(v)%3 == 1 {
		draws, offset = int(v[0].Value), 1
	}
	if draws < 1 || draws > 1024 || len(v) <= offset || (len(v)-offset)%3 != 0 {
		return SkyRewardGroup{}, fmt.Errorf("invalid booster pool shape")
	}
	g := SkyRewardGroup{Draws: draws}
	for i := offset; i < len(v); i += 3 {
		item, weight, count := v[i].Value, v[i+1].Value, v[i+2].Value
		if (item <= 0 && item != -1) || weight < 0 || count <= 0 {
			return SkyRewardGroup{}, fmt.Errorf("invalid weighted reward")
		}
		if weight == 0 {
			continue
		}
		tmpl := uint32(item)
		if item == -1 {
			tmpl = 0
		}
		g.Entries = append(g.Entries, BoosterEntry{Template: tmpl, Weight: uint32(weight), Count: uint32(count)})
	}
	if len(g.Entries) == 0 {
		return SkyRewardGroup{}, fmt.Errorf("empty booster pool")
	}
	return g, nil
}
