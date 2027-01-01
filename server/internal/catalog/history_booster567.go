package catalog

import (
	"fmt"
	"strings"
)

// HistoryBooster567 describes the plain weighted pools in the historical
// 56.7 shop. Each group, including groups in a second block, draws once.
type HistoryBooster567 struct {
	Pools                   [][]BoosterEntry
	Material, MaterialCount uint32
	Jobs                    []string
	NoRaid, CheckOwned      bool
}

func ParseHistoryBooster567(s Script) (HistoryBooster567, error) {
	var out HistoryBooster567
	start, inBlock := 0, false
	typed, purchase := false, false
	for i := 0; i < len(s.Cells); {
		field := s.Cells[i]
		if field.Type != 3 {
			return out, fmt.Errorf("unexpected booster field")
		}
		i++
		first := i
		for i < len(s.Cells) && s.Cells[i].Type != 3 {
			i++
		}
		args := s.Cells[first:i]
		if inBlock {
			switch field.Text {
			case "[/booster info]":
				if len(args) != 0 || len(out.Pools) == start {
					return out, fmt.Errorf("empty booster block")
				}
				inBlock = false
				continue
			case "[etc]", "[cera]", "[creature]", "[equipment]", "[stackable]":
				if i >= len(s.Cells) || s.Cells[i].Text != "[/"+field.Text[1:] || len(out.Pools) >= 32 {
					return out, fmt.Errorf("invalid booster group %s", field.Text)
				}
				i++
				pool, err := parseWeightedGroup(args)
				if err != nil {
					return out, err
				}
				positive := false
				for _, r := range pool {
					positive = positive || r.Weight != 0
				}
				if !positive {
					return out, fmt.Errorf("empty weighted pool")
				}
				out.Pools = append(out.Pools, pool)
				continue
			default:
				return out, fmt.Errorf("unexpected booster group %s", field.Text)
			}
		}
		switch field.Text {
		case "[stackable type]":
			if typed || len(args) != 2 || args[0].Type != 6 || args[0].Text != "[booster]" || args[1].Type != 0 || args[1].Value != 0 {
				return out, fmt.Errorf("not an ordinary booster")
			}
			typed = true
		case "[booster info]":
			if len(args) != 0 {
				return out, fmt.Errorf("unexpected booster header")
			}
			start, inBlock = len(out.Pools), true
		case "[usable job]":
			if len(args) == 0 || len(out.Jobs) != 0 {
				return out, fmt.Errorf("invalid booster professions")
			}
			for _, arg := range args {
				if arg.Type != 6 || arg.Text == "" {
					return out, fmt.Errorf("invalid booster profession")
				}
				out.Jobs = append(out.Jobs, strings.ToLower(arg.Text))
			}
		case "[need material]":
			if len(args) != 2 || out.Material != 0 || args[0].Type != 0 || args[1].Type != 0 || args[0].Value <= 2 || args[1].Value <= 0 {
				return out, fmt.Errorf("invalid booster cost")
			}
			out.Material, out.MaterialCount = uint32(args[0].Value), uint32(args[1].Value)
		case "[action usable place]":
			village, room := false, false
			for _, arg := range args {
				switch arg.Text {
				case "[village]":
					village = true
				case "[seria room]":
					room = true
				case "[dont use assult]":
					out.NoRaid = true
				default:
					return out, fmt.Errorf("unhandled booster location %s", arg.Text)
				}
			}
			if !village || !room {
				return out, fmt.Errorf("incomplete booster location")
			}
		case "[purchase limit]":
			if len(args) != 3 || args[1].Text != "accumulate" || args[2].Type != 0 || args[2].Value < 1 {
				return out, fmt.Errorf("invalid NPC purchase limit")
			}
			purchase = true
		case "[check already own]":
			out.CheckOwned = true
		case "[name]", "[explain]", "[flavor text]", "[grade]", "[rarity]", "[/usable job]",
			"[attach type]", "[minimum level]", "[icon]", "[icon marks]", "[/icon marks]",
			"[move wav]", "[stack limit]", "[hide booster info]", "[/action usable place]",
			"[impossible contents]", "[/impossible contents]", "[/need material]", "[item category]",
			"[/item category]", "[/purchase limit]", "[trade limit]",
			"[price]", "[value]", "[additional effect ani]", "[bidding start price]", "[field image]",
			"[booster result period restrict item]", "[check inven slot]", "[cool time]", "[set disjoint instance type]":
			// The permanent archive omits expiry. Bag placement is checked by
			// the transaction. Shop quotas don't change the draw probabilities.
		case "[mulit open limit]", "[disable open at once]":
			if !BoosterBatchMetadata567(field.Text, args) {
				return out, fmt.Errorf("invalid booster batch metadata")
			}
		default:
			return out, fmt.Errorf("unsupported historical booster condition %s", field.Text)
		}
	}
	if !typed || len(out.Jobs) == 0 || inBlock || len(out.Pools) == 0 {
		return out, fmt.Errorf("incomplete historical booster")
	}
	if purchase {
		// The paired [need material] belongs to the NPC shop exchange.
		// Consuming a box in the inventory must not charge it again.
		out.Material, out.MaterialCount = 0, 0
	}
	return out, nil
}
