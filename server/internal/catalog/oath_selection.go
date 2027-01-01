package catalog

import (
	"fmt"
	"slices"

	"dnflocal/internal/pvf"
)

// OathSelections indexes only groups with an explicit equipment list.
// The same file also contains generic small nodes and material groups.
type OathSelections struct {
	items map[uint32]*oathGroup
}

type oathGroup struct {
	index   uint32 // PVF [oath index], shared by all tiers of one oath
	choices []uint32
}

func (l *PVFEquipmentLookup) OathSelections() (*OathSelections, error) {
	if l == nil || l.archive == nil {
		return nil, fmt.Errorf("oath selection requires a PVF source")
	}
	cells, err := l.archive.Tokens("etc/115lvability2/oathsystemscript.cos")
	if err != nil {
		return nil, err
	}
	return parseOathSelections(cells)
}

func parseOathSelections(cells []pvf.Token) (*OathSelections, error) {
	groups, err := textBlocks(cells, "group")
	if err != nil {
		return nil, err
	}
	out := &OathSelections{items: make(map[uint32]*oathGroup)}
	seen := map[uint32]bool{}
	for _, group := range groups {
		header := group
		for i, t := range group {
			if t.Type == 3 && t.Text == "[oath info]" {
				header = group[:i]
				break
			}
		}
		items, ok := ordinarySectionTokens(header, "[item index]")
		if !ok {
			continue
		}
		index, _, valid := ordinarySingleInt(header, "[oath index]")
		if len(items) == 0 || !valid || index <= 0 || seen[uint32(index)] {
			return nil, fmt.Errorf("invalid oath group %d", index)
		}
		g := &oathGroup{index: uint32(index)}
		seen[g.index] = true
		nodes, err := textBlocks(group, "oath info")
		if err != nil {
			return nil, err
		}
		for _, node := range nodes {
			if kind := section(node, "[type]"); len(kind) != 1 || kind[0].Text != "big" {
				continue
			}
			v, _, valid := ordinarySingleInt(node, "[index]")
			if !valid || v <= 0 || slices.Contains(g.choices, uint32(v)) {
				return nil, fmt.Errorf("invalid oath %d node %d", index, v)
			}
			g.choices = append(g.choices, uint32(v))
		}
		if len(g.choices) == 0 {
			return nil, fmt.Errorf("oath %d has no big nodes", index)
		}
		slices.Sort(g.choices)
		for _, token := range items {
			id := uint32(token.Value)
			if token.Type != 0 || token.Value <= 0 || out.items[id] != nil {
				return nil, fmt.Errorf("invalid oath item %d", id)
			}
			out.items[id] = g
		}
	}
	if len(out.items) == 0 {
		return nil, fmt.Errorf("no oath choices in script")
	}
	return out, nil
}

// Group returns a nonzero script identifier and its default big node.
func (r *OathSelections) Group(item uint32) (index, initial uint32) {
	if r != nil {
		if g := r.items[item]; g != nil {
			return g.index, g.choices[0]
		}
	}
	return 0, 0
}

func (r *OathSelections) Allows(item, choice uint32) bool {
	return r != nil && r.items[item] != nil && slices.Contains(r.items[item].choices, choice)
}

// SeasonMistOaths reads the native level->common oath template triples, never a
// client-provided free template or a fixed level-100 assumption.
func (l *PVFEquipmentLookup) SeasonMistOaths() (map[uint32]uint32, error) {
	if l == nil || l.archive == nil {
		return nil, fmt.Errorf("missing oath script")
	}
	cells, err := l.archive.Tokens("etc/115lvability2/oathsystemscript.cos")
	if err != nil {
		return nil, err
	}
	block, err := textSingleBlock(cells, "seasonlevel oath item")
	if err != nil || len(block) == 0 || len(block)%3 != 0 {
		return nil, fmt.Errorf("invalid mist oath thresholds")
	}
	out := map[uint32]uint32{}
	for i := 0; i < len(block); i += 3 {
		lev, id := block[i], block[i+1]
		if lev.Type != 0 || id.Type != 0 || lev.Value <= 0 || id.Value <= 0 || block[i+2].Type != 6 || out[uint32(lev.Value)] != 0 {
			return nil, fmt.Errorf("invalid mist oath threshold")
		}
		out[uint32(lev.Value)] = uint32(id.Value)
	}
	return out, nil
}
