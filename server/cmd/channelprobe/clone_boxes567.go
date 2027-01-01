package main

import (
	"fmt"
	"slices"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

var cloneBoxes567 = map[uint32][]string{
	490720304: {"[hat avatar]", "[hair avatar]", "[face avatar]", "[breast avatar]", "[coat avatar]", "[waist avatar]", "[pants avatar]", "[shoes avatar]"},
	490719909: {"[skin avatar]"},
	490719908: {"[weapon avatar]"},
}

// The three selectors and their 146 equipment scripts match the base PVF.
// Only these six coats changed option IDs in 56.7.15 skill/abilitydatas.dat.
func cloneAbility567(id uint32, opts []uint16) []uint16 {
	switch id {
	case 405500144:
		return append(slices.Clone(opts), 125)
	case 407500159:
		return slices.DeleteFunc(slices.Clone(opts), func(v uint16) bool { return v == 0 })
	case 406500154:
		return append(slices.Clone(opts), 180)
	case 408500145:
		return append(slices.DeleteFunc(slices.Clone(opts), func(v uint16) bool { return v == 55 }), 113, 114)
	case 415500209:
		return append(slices.Clone(opts), 108)
	case 417500024:
		return append(slices.Clone(opts), 107)
	}
	return opts
}

func bindCloneBoxes567(c catalog.AvatarBoxes, t *catalog.UpgradeTicketCatalog, eq *catalog.PVFEquipmentLookup) error {
	if t == nil || eq == nil || !t.Source.PermanentItems || c.Items == nil || c.Boxes == nil {
		return fmt.Errorf("missing clone avatar sources")
	}
	for id, parts := range cloneBoxes567 {
		box, ok := t.StackableDef(id)
		if !ok || box.MinimumLevel != 1 || box.Kind != "[booster selection]" || box.Source.Path != fmt.Sprintf("stackable/cash/chn_%d.stk", id) {
			return fmt.Errorf("invalid clone selector %d", id)
		}
		n, flag := 1, int32(4)
		if id == 490720304 {
			n, flag = 18, 3
		}
		mode := catalog.SectionTokens(box.Source, "[booster selection num]")
		groups, err := catalog.InspectBoxChoices(box.Source)
		if err != nil || len(mode) != 1 || mode[0].Type != 0 || mode[0].Value != 0 || len(groups) != n {
			return fmt.Errorf("clone selector %d categories: %d, %v", id, len(groups), err)
		}
		for j, g := range groups {
			if int(g.Category) != j || g.Subcategory != 0 || g.Group != "[avatar]" || len(g.Rows) != len(parts) {
				return fmt.Errorf("invalid clone selector %d category %d", id, j)
			}
			for i, r := range g.Rows {
				item, ok := eq.Item(uint32(r[0]))
				if !ok || item.Kind != parts[i] || r[1] != 1 || r[2] != flag || r[3] != 0 {
					return fmt.Errorf("invalid clone selector %d avatar %d at %d/%d", id, r[0], j, i)
				}
				opts, err := eq.AvatarOptions(item)
				if err != nil || len(opts) == 0 {
					return fmt.Errorf("invalid avatar options %d: %v", item.ID, err)
				}
				c.Items[item.ID] = catalog.AvatarChoiceItem{Item: item, Options: cloneAbility567(item.ID, opts)}
			}
		}
		c.Boxes[id] = catalog.AvatarBox{Source: box.Source, Categories: groups, MinimumLevel: 1}
		delete(c.Pending, id)
	}
	return nil
}

// 490720446 has the same shop-only cost / account quota fields as
// 490720369. Never charge the exchange price again when opening it.
func openStarBox567(s *characters.Store, role characters.Role, slot uint16, count uint32, t *catalog.UpgradeTicketCatalog, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	const id = 490720446
	box, ok := t.StackableDef(id)
	lo, hi, _ := characters.StackableSlotRange("[booster]")
	cost := catalog.SectionTokens(box.Source, "[need material]")
	limit := catalog.SectionTokens(box.Source, "[purchase limit]")
	r := catalog.SectionTokens(box.Source, "[etc]")
	if !ok || !t.Source.PermanentItems || box.Kind != "[booster]" || int32(role.Level) < box.MinimumLevel || slot < lo || slot > hi || !boosterBatchAllowed567(id, count, permits) ||
		len(cost) != 2 || cost[0].Value != 490720303 || cost[1].Value != 40 ||
		len(limit) != 3 || limit[0].Text != "account" || limit[1].Text != "accumulate" || limit[2].Value != 20 ||
		len(r) != 4 || r[0].Value != 1 || r[1].Value != 490718835 || r[2].Value != 1000 || r[3].Value != 500 {
		return characters.Item{}, nil, fmt.Errorf("invalid starlight box or exchange table")
	}
	return openStackableGroups(s, role, slot, count, t, box, [][]catalog.BoosterEntry{{{Template: uint32(r[1].Value), Weight: uint32(r[2].Value), Count: uint32(r[3].Value)}}}, permits...)
}
