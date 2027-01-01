package main

import (
	"fmt"
	"slices"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

const (
	fateOrbSelection       = 490718496
	fateOrbSelectionSummer = 490719882
)

// These particular [need material] rows describe the NPC exchange price.
// An owned selector spends just the box, even when it came from another box.
func parseExchangeSelection(box catalog.Item) (singleSelection, error) {
	var empty singleSelection
	var wanted []int32
	var material, price int32
	var width int
	path := fmt.Sprintf("stackable/10327001/%d.stk", box.ID)
	switch box.ID {
	case characters.AbyssScaleBox:
		path = "stackable/10348001/10348799.stk"
		wanted = []int32{10327013, 10327014, 10327015, 10327018}
	case fateOrbSelection, fateOrbSelectionSummer:
		path = fmt.Sprintf("stackable/cash/chn_%d.stk", box.ID)
		if box.ID == fateOrbSelection {
			wanted = []int32{490718491, 490718492, 490718493, 490718494, 490718495}
		} else {
			wanted = []int32{490719877, 490719878, 490719879, 490719880, 490719881}
		}
		material, price = 490718525, 800
	case 10327013:
		width, material, price = 1, 10307438, 900
	case 10327014, 10327018:
		width, material, price = 3, 10307438, 500
	case 10327015:
		width, material, price = 5, 10307438, 500
	default:
		return empty, fmt.Errorf("unknown exchange selection")
	}
	if box.Source.Path != path || box.Kind != "[booster selection]" || !box.Stackable {
		return empty, fmt.Errorf("exchange selector source mismatch")
	}
	raw := box.Source.Cells
	script := box.Source
	script.Cells = make([]pvf.Token, 0, len(raw))
	cost, groups := false, 0
	for i := 0; i < len(raw); {
		switch raw[i].Text {
		case "[need material]":
			if cost || material == 0 || i+3 >= len(raw) || raw[i].Type != 3 ||
				raw[i+1].Type != 0 || raw[i+1].Value != material || raw[i+2].Type != 0 || raw[i+2].Value != price ||
				raw[i+3].Type != 3 || raw[i+3].Text != "[/need material]" {
				return empty, fmt.Errorf("invalid exchange price")
			}
			cost = true
			i += 4
			continue
		case "[booster select category]":
			// Keep each original job/growth coordinate. 23 of the 90
			// cells are placeholders and must never select the next job.
			if width > 0 {
				if i+3 >= len(raw) || raw[i].Type != 3 || raw[i+1].Type != 0 || raw[i+2].Type != 0 ||
					int(raw[i+1].Value) != groups/5 || int(raw[i+2].Value) != groups%5 || raw[i+3].Type != 3 {
					return empty, fmt.Errorf("invalid abyss class coordinates")
				}
				groups++
				if raw[i+3].Text == "[/booster select category]" {
					i += 4
					continue
				}
			}
		}
		script.Cells = append(script.Cells, raw[i])
		i++
	}
	if cost != (material != 0) {
		return empty, fmt.Errorf("missing exchange price")
	}
	plan, err := parseSingleSelection(script)
	if err != nil {
		return empty, err
	}
	if plan.mode != 1 {
		return empty, fmt.Errorf("expected exactly one exchange selection")
	}
	if width > 0 {
		if groups != 90 || len(plan.groups) != 67 {
			return empty, fmt.Errorf("incomplete abyss selector")
		}
		for _, g := range plan.groups {
			if g.Group != "[equipment]" || len(g.Rows) != width {
				return empty, fmt.Errorf("invalid abyss equipment choices")
			}
			for _, row := range g.Rows {
				if row[1] != 1 {
					return empty, fmt.Errorf("invalid abyss equipment quantity")
				}
			}
		}
		return plan, nil
	}
	if len(plan.groups) != 1 {
		return empty, fmt.Errorf("unexpected exchange categories")
	}
	g := &plan.groups[0]
	if g.Category != 0 || g.Subcategory != 0 || len(g.Rows) != len(wanted) {
		return empty, fmt.Errorf("invalid exchange category")
	}
	// parseSingleSelection already rejects duplicate IDs within a category.
	for _, row := range g.Rows {
		if row[1] != 1 || !slices.Contains(wanted, row[0]) {
			return empty, fmt.Errorf("invalid exchange reward")
		}
	}
	if box.ID == characters.AbyssScaleBox && g.Group == "[equipment]" {
		// The four choices are sub-boxes even though the outer table
		// places them under [equipment]. Never infer this for other items.
		g.Group = "[stackable]"
		plan.rewardKind = "[booster selection]"
	} else if (box.ID == fateOrbSelection || box.ID == fateOrbSelectionSummer) && g.Group == "[stackable]" {
		plan.rewardKind = "[enchant waste]"
	} else {
		return empty, fmt.Errorf("invalid exchange reward type")
	}
	return plan, nil
}
