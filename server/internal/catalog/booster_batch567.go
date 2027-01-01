package catalog

import (
	"dnflocal/internal/pvf"
	"fmt"
)

// Current CN567 ordinary C160 opens accept an actual u32 count. The
// conservative 1500 default is confirmed by the current Sky box UI, not a
// claim that every unlabelled PVF script has a native explicit 1500 value.
// Explicit source limits and single-only labels always take precedence.
const DefaultBoosterBatch567 uint32 = 1500

func BoosterBatchLimit567(item Item) (uint32, error) {
	if item.ID == 0 || !item.Stackable || len(item.Source.Cells) == 0 {
		return 0, fmt.Errorf("booster batch source unavailable")
	}
	// Selection grammar remains a separate handler; a plain fixed selection
	// can use this policy only once that handler verifies the actual plan.
	if item.Kind != "[booster]" && item.Kind != "[booster selection]" {
		return 1, nil
	}
	limit := DefaultBoosterBatch567
	disabled := false
	seen := map[string]bool{}
	for i, t := range item.Source.Cells {
		if t.Type != 3 {
			continue
		}
		switch t.Text {
		case "[mulit open limit]", "[disable open at once]":
			if seen[t.Text] {
				return 0, fmt.Errorf("duplicate booster batch rule")
			}
			seen[t.Text] = true
			j := i + 1
			for j < len(item.Source.Cells) && item.Source.Cells[j].Type != 3 {
				j++
			}
			args := item.Source.Cells[i+1 : j]
			if t.Text == "[disable open at once]" {
				if len(args) != 0 {
					return 0, fmt.Errorf("invalid single-box marker")
				}
				disabled = true
			} else {
				if len(args) != 1 || args[0].Type != 0 || args[0].Value <= 0 || args[0].Value > 10000 {
					return 0, fmt.Errorf("invalid source opening limit")
				}
				limit = uint32(args[0].Value)
			}
		case "[action type multi open]":
			return 0, fmt.Errorf("separate multi-action item protocol")
		}
	}
	if disabled {
		return 1, nil
	}
	return limit, nil
}

// Strict package parsers may recognize only the proven quantitative marker
// syntax without relaxing unrelated conditions.
func BoosterBatchMetadata567(tag string, args []pvf.Token) bool {
	switch tag {
	case "[disable open at once]":
		return len(args) == 0
	case "[mulit open limit]":
		return len(args) == 1 && args[0].Type == 0 && args[0].Value > 0 && args[0].Value <= 10000
	default:
		return false
	}
}
