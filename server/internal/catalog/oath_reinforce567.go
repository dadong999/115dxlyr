package catalog

import (
	"fmt"

	"dnflocal/internal/pvf"
)

// OathReinforce567 is the [oath reinforce] table from
// etc/115lvability2/oathsystemscript.cos: nine sequential levels, each with
// three ability options and two payment groups (materials or gold).
type OathReinforce567 struct {
	MaxLevel int
	levels   map[int]OathReinforceLevel567
}

type OathReinforceOption567 struct {
	AbilityType int32
	Points      int32
}

// OathReinforceCost567 uses Template 0 for gold.
type OathReinforceCost567 struct {
	Template uint32
	Count    uint32
}

type OathReinforceLevel567 struct {
	Index   int
	Options []OathReinforceOption567
	Costs   map[int][]OathReinforceCost567
}

func LoadOathReinforce567(a *pvf.Archive) (*OathReinforce567, error) {
	if a == nil {
		return nil, fmt.Errorf("oath reinforcement requires a PVF source")
	}
	cells, err := a.Tokens("etc/115lvability2/oathsystemscript.cos")
	if err != nil {
		return nil, err
	}
	return parseOathReinforce567(cells)
}

func parseOathReinforce567(cells []pvf.Token) (*OathReinforce567, error) {
	block, err := textSingleBlock(cells, "oath reinforce")
	if err != nil {
		return nil, err
	}
	maxLevel, present, valid := ordinarySingleInt(block, "[max level available]")
	if !valid || !present || maxLevel < 1 || maxLevel > 9 {
		return nil, fmt.Errorf("invalid oath reinforcement max level")
	}
	slots, err := textBlocks(block, "level slot")
	if err != nil {
		return nil, err
	}
	out := &OathReinforce567{MaxLevel: int(maxLevel), levels: map[int]OathReinforceLevel567{}}
	for _, slot := range slots {
		index, present, valid := ordinarySingleInt(slot, "[index]")
		if !valid {
			return nil, fmt.Errorf("invalid oath reinforcement level index")
		}
		if !present || index == 0 {
			continue
		}
		if index < 0 || index > maxLevel {
			return nil, fmt.Errorf("oath reinforcement level %d out of range", index)
		}
		lv := OathReinforceLevel567{Index: int(index), Costs: map[int][]OathReinforceCost567{}}
		opts, err := textBlocks(slot, "option slot")
		if err != nil {
			return nil, err
		}
		for _, opt := range opts {
			at, present, valid := ordinarySingleInt(opt, "[ability type]")
			if !valid || !present || at <= 0 || at > 255 {
				return nil, fmt.Errorf("invalid oath reinforcement option at level %d", index)
			}
			points := int64(0)
			if p, present, valid := ordinarySingleInt(opt, "[oath point]"); !valid {
				return nil, fmt.Errorf("invalid oath reinforcement points at level %d", index)
			} else if present {
				points = p
			}
			lv.Options = append(lv.Options, OathReinforceOption567{AbilityType: int32(at), Points: int32(points)})
		}
		reqs, err := textBlocks(slot, "required item")
		if err != nil {
			return nil, err
		}
		for _, req := range reqs {
			groups, err := textBlocks(req, "group")
			if err != nil {
				return nil, err
			}
			for _, g := range groups {
				if len(g) == 0 || g[0].Type != 0 || (len(g)-1)%2 != 0 {
					return nil, fmt.Errorf("invalid oath reinforcement cost group at level %d", index)
				}
				gid := int(g[0].Value)
				if gid <= 0 {
					return nil, fmt.Errorf("invalid oath reinforcement cost group id %d", gid)
				}
				for i := 1; i+1 < len(g); i += 2 {
					if g[i].Type != 0 || g[i+1].Type != 0 || g[i].Value < 0 || g[i+1].Value <= 0 {
						return nil, fmt.Errorf("invalid oath reinforcement cost at level %d", index)
					}
					lv.Costs[gid] = append(lv.Costs[gid], OathReinforceCost567{Template: uint32(g[i].Value), Count: uint32(g[i+1].Value)})
				}
			}
		}
		out.levels[int(index)] = lv
	}
	for lv := 1; lv <= out.MaxLevel; lv++ {
		level, ok := out.levels[lv]
		if !ok || len(level.Options) == 0 || len(level.Costs[1]) == 0 || len(level.Costs[2]) == 0 {
			return nil, fmt.Errorf("incomplete oath reinforcement level %d", lv)
		}
	}
	return out, nil
}

func (r *OathReinforce567) Level(level int) (OathReinforceLevel567, bool) {
	if r == nil {
		return OathReinforceLevel567{}, false
	}
	lv, ok := r.levels[level]
	return lv, ok
}

// Option returns the ability type for a zero-based option slot of the level.
func (l OathReinforceLevel567) Option(index int) (OathReinforceOption567, bool) {
	if index < 0 || index >= len(l.Options) {
		return OathReinforceOption567{}, false
	}
	return l.Options[index], true
}
