package catalog

import (
	"fmt"

	"dnflocal/internal/pvf"
)

// 56.7.15 装备调适/升品规则，对照 C# PvfEquipment115.Quote/AwakeningQuote.
// 数据来自 etc/115lvability/equipmentawakeningoptionsystem.cos:
//
//	[max awakening] 3
//	[infos]
//	 [info]
//	  [condition] 115 `epic` 0
//	  [need materials]
//	   [group] 1
//	    <awakening> <pairs> <item> <count> ...   (每阶一行)
//	   [/group]
//	  [/need materials]
//	  [refund materials] ... [/refund materials]
//	  [rates] <awakening> <rate> ... [/rates]
//	  [upgrade result] <item> <n> <next...> ... [/upgrade result]
//	 [/info]
//	[/infos]
const equipmentAwakeningScriptCN = "etc/115lvability/equipmentawakeningoptionsystem.cos"

type AwakeningMaterial struct {
	Item  uint32
	Count uint32
}

type AwakeningQuote struct {
	Maximum   int
	Rate      int
	Materials []AwakeningMaterial
	Refund    []AwakeningMaterial
	Upgrades  []uint32
}

type awakeningRule struct {
	level    int32
	rarity   string
	category int32
	groups   map[int32][]int32
	refund   []int32
	rates    map[int]int
	upgrades map[uint32][]uint32
}

type EquipmentAwakeningCatalog struct {
	Maximum int
	rules   []*awakeningRule
	byItem  map[uint32]*awakeningRule
}

func ImportEquipmentAwakening(a *pvf.Archive) (*EquipmentAwakeningCatalog, error) {
	if a == nil {
		return nil, fmt.Errorf("equipment awakening requires a script source")
	}
	cells, err := a.Tokens(equipmentAwakeningScriptCN)
	if err != nil {
		return nil, err
	}
	maximum, ok, err := textOptionalInt(cells, "max awakening")
	if err != nil || !ok || maximum <= 0 {
		return nil, fmt.Errorf("equipment awakening: invalid [max awakening]")
	}
	infos, err := textSingleBlock(cells, "infos")
	if err != nil {
		return nil, fmt.Errorf("equipment awakening: %w", err)
	}
	blocks, err := textBlocks(infos, "info")
	if err != nil {
		return nil, fmt.Errorf("equipment awakening: %w", err)
	}
	out := &EquipmentAwakeningCatalog{Maximum: int(maximum), byItem: map[uint32]*awakeningRule{}}
	for bi, block := range blocks {
		rule := &awakeningRule{groups: map[int32][]int32{}, rates: map[int]int{}, upgrades: map[uint32][]uint32{}}
		var sawCondition, sawMaterials, sawRates, sawUpgrade bool
		for _, sec := range textSections(block) {
			switch sec.name {
			case "condition":
				if len(sec.values) != 3 || sec.values[0].Type != 0 || sec.values[1].Type != 6 || sec.values[2].Type != 0 {
					return nil, fmt.Errorf("equipment awakening info %d: invalid [condition]", bi)
				}
				rule.level, rule.rarity, rule.category = sec.values[0].Value, sec.values[1].Text, sec.values[2].Value
				sawCondition = true
			case "rates":
				nums, err := textBlockInts(sec.values)
				if err != nil || len(nums)%2 != 0 || len(nums) == 0 {
					return nil, fmt.Errorf("equipment awakening info %d: invalid [rates]", bi)
				}
				for i := 0; i < len(nums); i += 2 {
					rule.rates[int(nums[i])] = int(nums[i+1])
				}
				sawRates = true
			case "refund materials":
				nums, err := textBlockInts(sec.values)
				if err != nil {
					return nil, fmt.Errorf("equipment awakening info %d: invalid [refund materials]", bi)
				}
				rule.refund = nums
			case "upgrade result":
				nums, err := textBlockInts(sec.values)
				if err != nil {
					return nil, fmt.Errorf("equipment awakening info %d: invalid [upgrade result]", bi)
				}
				for i := 0; i < len(nums); {
					item := uint32(nums[i])
					i++
					if i >= len(nums) {
						return nil, fmt.Errorf("equipment awakening info %d: truncated upgrade result", bi)
					}
					n := int(nums[i])
					i++
					if n < 0 || n > len(nums)-i {
						return nil, fmt.Errorf("equipment awakening info %d: invalid upgrade result count", bi)
					}
					next := make([]uint32, n)
					for j := 0; j < n; j++ {
						next[j] = uint32(nums[i+j])
					}
					i += n
					rule.upgrades[item] = next
				}
				sawUpgrade = true
			}
		}
		mats, err := textSingleBlock(block, "need materials")
		if err != nil {
			return nil, fmt.Errorf("equipment awakening info %d: %w", bi, err)
		}
		groups, err := textBlocks(mats, "group")
		if err != nil {
			return nil, fmt.Errorf("equipment awakening info %d: %w", bi, err)
		}
		for _, g := range groups {
			nums, err := textBlockInts(g)
			if err != nil || len(nums) < 2 {
				return nil, fmt.Errorf("equipment awakening info %d: invalid [group]", bi)
			}
			rule.groups[nums[0]] = nums[1:]
		}
		if len(rule.groups) > 0 {
			sawMaterials = true
		}
		if !sawCondition || !sawMaterials || !sawRates || !sawUpgrade {
			return nil, fmt.Errorf("equipment awakening info %d: incomplete rule", bi)
		}
		out.rules = append(out.rules, rule)
		for item := range rule.upgrades {
			if _, dup := out.byItem[item]; !dup {
				out.byItem[item] = rule
			}
		}
	}
	if len(out.rules) == 0 {
		return nil, fmt.Errorf("equipment awakening: no rules")
	}
	return out, nil
}

// awakeningCost mirrors PvfEquipment115.Cost: rows are repeated
// (awakening, pairCount, item, count...). allowShort permits the terminal
// non-upgradable row that declares one more pair than it supplies.
func awakeningCost(rows []int32, wanted int, allowShort bool) ([]AwakeningMaterial, bool) {
	for i := 0; i < len(rows); {
		level := int(rows[i])
		i++
		if i >= len(rows) {
			return nil, false
		}
		n := int(rows[i])
		i++
		remaining := len(rows) - i
		available := remaining / 2
		if n < 0 || n > available {
			if allowShort && level == wanted && n > 0 && available > 0 && remaining%2 == 0 {
				n = available
			} else {
				return nil, false
			}
		}
		var out []AwakeningMaterial
		for j := 0; j < n; j++ {
			out = append(out, AwakeningMaterial{Item: uint32(rows[i+j*2]), Count: uint32(rows[i+j*2+1])})
		}
		i += n * 2
		if level == wanted {
			return out, true
		}
	}
	return nil, false
}

// Quote mirrors PvfEquipment115.Quote(item, awakening, materialGroup).
func (c *EquipmentAwakeningCatalog) Quote(item uint32, awakening int, group int32) (AwakeningQuote, bool) {
	if c == nil || awakening < 0 || awakening > c.Maximum {
		return AwakeningQuote{}, false
	}
	rule := c.byItem[item]
	if rule == nil {
		return AwakeningQuote{}, false
	}
	rows, ok := rule.groups[group]
	if !ok {
		return AwakeningQuote{}, false
	}
	rate, ok := rule.rates[awakening]
	if !ok {
		return AwakeningQuote{}, false
	}
	upgrades := rule.upgrades[item]
	allowShort := len(upgrades) == 0 && awakening == c.Maximum
	mats, ok := awakeningCost(rows, awakening, allowShort)
	if !ok {
		return AwakeningQuote{}, false
	}
	refund, ok := awakeningCost(rule.refund, awakening, false)
	if !ok {
		return AwakeningQuote{}, false
	}
	return AwakeningQuote{Maximum: c.Maximum, Rate: rate, Materials: mats, Refund: refund, Upgrades: upgrades}, true
}

// RefundFor mirrors ResetAwakening: refund is level-wide and independent of
// the selected forward-payment group, trying groups 1, 0 and 2 in that order.
func (c *EquipmentAwakeningCatalog) RefundFor(item uint32, awakening int) ([]AwakeningMaterial, bool) {
	for _, group := range []int32{1, 0, 2} {
		if quote, ok := c.Quote(item, awakening, group); ok {
			return quote.Refund, true
		}
	}
	return nil, false
}
