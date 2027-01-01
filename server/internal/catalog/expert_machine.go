package catalog

import (
	"fmt"
	"sort"
	"strings"

	"dnflocal/internal/pvf"
)

// ---------------------------------------------------------------------------
// CN110 专家机械目录 (C# Cn110ExpertMachineCatalog, C236 维修 / C240 升级)
// ---------------------------------------------------------------------------

const (
	expertMachineScript = "character/expertjob/disjointer.exj"
	expertMachineLimits = "character/expertjob.etc"
)

// ExpertMachineRepairRule mirrors Cn110ExpertMachineCatalog.RepairRule.
type ExpertMachineRepairRule struct {
	FullCost  uint32
	Endurance uint32
}

// ExpertMachineCatalog mirrors the C# catalog: the repair table is read from
// [endurance repair cost] and the upgrade table from [upgrade cost], both in
// (grade, value) pairs. The upgrade table must line up with the repair table
// grade by grade, which the C# constructor rejects otherwise.
type ExpertMachineCatalog struct {
	Repairs  []ExpertMachineRepairRule
	Upgrades []uint32
	// Thresholds is [expertness exp] row 0 of the disassembler script and
	// Limits is [expertjob level limit] of character/expertjob.etc; both feed
	// Level, which gates an upgrade behind the available professional level.
	Thresholds []int32
	Limits     []ExpertMachineLimit
}

// ExpertMachineLimit mirrors one (expert level, character level) bound.
type ExpertMachineLimit struct {
	ExpertLevel    int32
	CharacterLevel int32
}

// ImportExpertMachineCatalog mirrors the C# constructor. Sections are matched
// case-insensitively on the bracketed label, as PvfTokens.Sections does.
func ImportExpertMachineCatalog(a *pvf.Archive) (*ExpertMachineCatalog, error) {
	if a == nil {
		return nil, fmt.Errorf("expert machine catalog requires a script source")
	}
	cells, err := a.Tokens(expertMachineScript)
	if err != nil {
		return nil, err
	}
	repair := sectionInts(cells, "endurance repair cost")
	if len(repair) == 0 || len(repair)%2 != 0 {
		return nil, fmt.Errorf("invalid disassembler repair table")
	}
	for _, n := range repair {
		if n <= 0 {
			return nil, fmt.Errorf("invalid disassembler repair table")
		}
	}
	upgrade := sectionInts(cells, "upgrade cost")
	if len(upgrade) != len(repair) {
		return nil, fmt.Errorf("invalid disassembler upgrade table")
	}
	out := &ExpertMachineCatalog{}
	for i := 0; i < len(repair); i += 2 {
		out.Repairs = append(out.Repairs, ExpertMachineRepairRule{
			FullCost:  uint32(repair[i]),
			Endurance: uint32(repair[i+1]),
		})
	}
	for i := 0; i < len(upgrade); i += 2 {
		grade, cost := upgrade[i], upgrade[i+1]
		if grade != int32(i/2+1) || cost < 0 || (i > 0 && cost == 0) {
			return nil, fmt.Errorf("invalid disassembler upgrade table")
		}
		out.Upgrades = append(out.Upgrades, uint32(cost))
	}
	experience, err := expertSectionValues(cells, "expertness exp")
	if err != nil {
		return nil, err
	}
	if len(experience) == 0 || len(experience)%3 != 0 {
		return nil, fmt.Errorf("invalid [expertness exp] in %s", expertMachineScript)
	}
	for i := 0; i < len(experience); i += 3 {
		if experience[i].Type != 0 {
			return nil, fmt.Errorf("invalid [expertness exp] in %s", expertMachineScript)
		}
		out.Thresholds = append(out.Thresholds, experience[i].Value)
	}
	if len(out.Thresholds) == 0 || out.Thresholds[0] < 1 {
		return nil, fmt.Errorf("unordered [expertness exp] in %s", expertMachineScript)
	}
	for i := 1; i < len(out.Thresholds); i++ {
		if out.Thresholds[i-1] >= out.Thresholds[i] {
			return nil, fmt.Errorf("unordered [expertness exp] in %s", expertMachineScript)
		}
	}
	limitCells, err := a.Tokens(expertMachineLimits)
	if err != nil {
		return nil, err
	}
	bounds := sectionInts(limitCells, "expertjob level limit")
	if len(bounds)%2 != 0 {
		return nil, fmt.Errorf("invalid [expertjob level limit]")
	}
	for i := 0; i < len(bounds); i += 2 {
		out.Limits = append(out.Limits, ExpertMachineLimit{
			ExpertLevel:    bounds[i],
			CharacterLevel: bounds[i+1],
		})
	}
	sort.Slice(out.Limits, func(i, j int) bool { return out.Limits[i].ExpertLevel < out.Limits[j].ExpertLevel })
	return out, nil
}

// Level mirrors Cn110ExpertJobCatalog.Level for the disassembler job: the raw
// level comes from the experience thresholds and is then capped by the
// (expert level, character level) limit table.
func (c *ExpertMachineCatalog) Level(experience uint32, characterLevel byte) int32 {
	if c == nil || len(c.Thresholds) == 0 {
		return 1
	}
	level := int32(1)
	for _, n := range c.Thresholds {
		if int64(experience) >= int64(n) {
			level++
		}
	}
	if level > int32(len(c.Thresholds)) {
		level = int32(len(c.Thresholds))
	}
	allowed := int32(0)
	for _, bound := range c.Limits {
		if allowed >= level || level < bound.ExpertLevel || int32(characterLevel) < bound.CharacterLevel {
			break
		}
		allowed++
	}
	if allowed < 1 {
		allowed = 1
	}
	if level < allowed {
		return level
	}
	return allowed
}

// Repair mirrors Cn110ExpertMachineCatalog.Repair: the native code subtracts
// the FLOOR of the remaining endurance fraction from the full price.
func (c *ExpertMachineCatalog) Repair(machineLevel, endurance uint32) (cost, after uint32, err error) {
	if c == nil || machineLevel == 0 || int(machineLevel) > len(c.Repairs) {
		return 0, 0, fmt.Errorf("no disassembler repair rule for the saved machine")
	}
	rule := c.Repairs[machineLevel-1]
	if endurance >= rule.Endurance {
		return 0, 0, fmt.Errorf("machine needs no repair or has invalid endurance")
	}
	cost = rule.FullCost - uint32(uint64(endurance)*uint64(rule.FullCost)/uint64(rule.Endurance))
	return cost, rule.Endurance, nil
}

// Upgrade mirrors Cn110ExpertMachineCatalog.Upgrade: the machine must already
// be fully repaired and its grade must be below the available professional
// level. The new grade adopts the endurance of the repair rule at that grade.
func (c *ExpertMachineCatalog) Upgrade(machineLevel, endurance uint32, jobLevel int32) (cost, level, after uint32, err error) {
	if c == nil || machineLevel == 0 || int(machineLevel) >= len(c.Upgrades) {
		return 0, 0, 0, fmt.Errorf("no next disassembler grade")
	}
	index := int(machineLevel)
	if endurance != c.Repairs[index-1].Endurance || int32(machineLevel) >= jobLevel {
		return 0, 0, 0, fmt.Errorf("machine must be repaired and below the available professional level")
	}
	return c.Upgrades[index], machineLevel + 1, c.Repairs[index].Endurance, nil
}

// expertLabel mirrors PvfToken.Label: kind 3 and kind 6 tokens whose text is
// wrapped in brackets own a label, lower-cased and trimmed.
func expertLabel(t pvf.Token) (label string, closing bool, ok bool) {
	if t.Type != 3 && t.Type != 6 {
		return "", false, false
	}
	s := strings.TrimSpace(t.Text)
	if len(s) < 2 || s[0] != '[' || s[len(s)-1] != ']' {
		return "", false, false
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if strings.HasPrefix(inner, "/") {
		return strings.ToLower(strings.TrimSpace(inner[1:])), true, true
	}
	return strings.ToLower(inner), false, true
}

// expertSectionValues collects the raw values of every section whose label
// matches name, mirroring sections.Where(...).SelectMany(s => s.Values).
func expertSectionValues(cells []pvf.Token, name string) ([]pvf.Token, error) {
	want := strings.ToLower(strings.TrimSpace(name))
	var out []pvf.Token
	for i := 0; i < len(cells); i++ {
		label, closing, ok := expertLabel(cells[i])
		if !ok || closing || label != want {
			continue
		}
		for j := i + 1; j < len(cells); j++ {
			if _, _, isLabel := expertLabel(cells[j]); isLabel {
				break
			}
			out = append(out, cells[j])
		}
	}
	return out, nil
}

// sectionInts collects every integer value of every section whose bracketed
// label matches name, mirroring sections.Where(...).SelectMany(s => s.Integers).
func sectionInts(cells []pvf.Token, name string) []int32 {
	values, err := expertSectionValues(cells, name)
	if err != nil {
		return nil
	}
	var out []int32
	for _, t := range values {
		if t.Type == 0 {
			out = append(out, t.Value)
		}
	}
	return out
}
