package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"slices"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

func odysseyBox(id uint32) bool {
	return id >= 10417789 && id <= 10417800 || id >= 10419342 && id <= 10419352 && id != 10419343 ||
		id == 10419523 || id == 10419524 || id == 10419538 ||
		id >= 10419741 && id <= 10419745 || id == 10420561
}

// Keep the actual category coordinates, including gaps in the 18x5 weapon
// grid. A recommendation is a UI hint only. In 10417792 a recommended anchor
// belongs to the previous tier, so only [equipment] authorizes a reward.
func odysseySelections(s catalog.Script) (singleSelection, error) {
	var plan singleSelection
	mode := catalog.SectionTokens(s, "[booster selection num]")
	if len(mode) != 1 || mode[0].Type != 0 || (mode[0].Value != 0 && mode[0].Value != 1) {
		return plan, fmt.Errorf("invalid Odyssey selection count")
	}
	plan.mode = mode[0].Value
	grid := catalog.SectionTokens(s, "[booster category num]")
	width, n := 1, 1
	if len(grid) == 3 && grid[0].Value == 2 && grid[1].Value == 18 && grid[2].Value == 5 {
		width, n = 5, 90
	} else if len(grid) != 1 || grid[0].Value != 0 {
		return plan, fmt.Errorf("unknown Odyssey selection grid")
	}
	seen := 0
	for pos := 0; pos < len(s.Cells); pos++ {
		t := s.Cells[pos:]
		if t[0].Type != 3 || t[0].Text != "[booster select category]" {
			continue
		}
		if len(t) < 4 || t[1].Type != 0 || t[2].Type != 0 || int(t[1].Value) != seen/width || int(t[2].Value) != seen%width {
			return plan, fmt.Errorf("invalid Odyssey category")
		}
		seen++
		if t[3].Text == "[/booster select category]" {
			continue
		}
		tag := 3
		if t[tag].Text == "[booster equipment grade]" && len(t) > tag+2 && t[tag+1].Type == 0 && t[tag+1].Value == 4 {
			tag += 2
		}
		if t[tag].Text == "[recommend]" && len(t) > tag+1 && t[tag+1].Type == 0 && t[tag+1].Value > 0 {
			tag += 2 + int(t[tag+1].Value)
		}
		group, length, err := selectionRowsAt(t, tag)
		if err != nil || group.Group != "[equipment]" && group.Group != "[stackable]" {
			return plan, fmt.Errorf("invalid Odyssey selection rows at category %d", seen)
		}
		plan.groups = append(plan.groups, group)
		pos += length - 1
	}
	if seen != n || len(plan.groups) == 0 {
		return plan, fmt.Errorf("incomplete Odyssey categories")
	}
	return plan, nil
}

func odysseyReward(t *catalog.UpgradeTicketCatalog, eq *catalog.PVFEquipmentLookup, group string, id, count uint32) (characters.BoosterReward, error) {
	r := characters.BoosterReward{Template: id, Count: count}
	if item, ok := t.StackableDef(id); ok {
		lo, hi, ok := characters.StackableSlotRange(item.Kind)
		if !ok || group == "[equipment]" || count > catalog.EffectiveStackLimit(item.StackLimit) {
			return r, fmt.Errorf("invalid Odyssey stack %d", id)
		}
		r.Stackable, r.SlotMin, r.SlotMax, r.StackLimit = true, lo, hi, item.StackLimit
		return r, nil
	}
	def, ok := eq.Item(id)
	if !ok || count != 1 || group == "[stackable]" {
		return r, fmt.Errorf("invalid Odyssey equipment %d", id)
	}
	// 10419342 puts both a hatched pet and an aura in [etc] sections.
	switch {
	case def.Kind == "[creature]" && characters.SupportedCreature(id, def.Kind):
		r.CreatureKind = def.Kind
	case def.Kind == "[aurora avatar]":
		r.Avatar = true
	default:
		if _, ok := characters.BodySlots[def.Kind]; !ok || group != "[equipment]" {
			return r, fmt.Errorf("unverified Odyssey equipment %d (%s)", id, def.Kind)
		}
	}
	r.Durability = def.Durability
	return r, nil
}

// Each fixed group contains exactly one outcome, and every group is awarded.
// [need material] is the exchange price already charged by C21, including
// for the four return pots. Opening one must never debit a second selector.
func odysseyFixed(s catalog.Script, t *catalog.UpgradeTicketCatalog, eq *catalog.PVFEquipmentLookup) ([]characters.BoosterReward, error) {
	cells := s.Cells
	start := slices.IndexFunc(cells, func(x pvf.Token) bool { return x.Type == 3 && x.Text == "[booster info]" })
	end := slices.IndexFunc(cells, func(x pvf.Token) bool { return x.Type == 3 && x.Text == "[/booster info]" })
	if start < 0 || end <= start+1 || (end-start-1)%6 != 0 {
		return nil, fmt.Errorf("invalid Odyssey booster groups")
	}
	var rewards []characters.BoosterReward
	for i := start + 1; i < end; i += 6 {
		f := cells[i : i+6]
		group := f[0].Text
		if f[0].Type != 3 || group != "[etc]" && group != "[equipment]" || f[5].Type != 3 || f[5].Text != "[/"+group[1:] ||
			f[1].Type != 0 || f[1].Value != 1 || f[2].Type != 0 || f[2].Value <= 2 ||
			f[3].Type != 0 || f[3].Value <= 0 || f[4].Type != 0 || f[4].Value < 1 {
			return nil, fmt.Errorf("unsupported Odyssey reward group")
		}
		r, err := odysseyReward(t, eq, group, uint32(f[2].Value), uint32(f[4].Value))
		if err != nil {
			return nil, err
		}
		rewards = append(rewards, r)
	}
	return rewards, nil
}

func openOdysseyBox(store *characters.Store, role characters.Role, id uint32, p []byte, t *catalog.UpgradeTicketCatalog, eq *catalog.PVFEquipmentLookup, town bool, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	if !town || store == nil || role.ID <= 0 || !odysseyBox(id) || len(p) < 8 || t == nil || eq == nil {
		return empty, nil, fmt.Errorf("Odyssey box requires town and a matching catalog")
	}
	ctx := context.Background()
	eligible, err := store.OdysseyShopEligible567(ctx, role.ID)
	if err != nil {
		return empty, nil, err
	}
	if !eligible {
		return empty, nil, fmt.Errorf("requires an Odyssey adventurer or graduate")
	}
	box, ok := t.StackableDef(id)
	slot := binary.LittleEndian.Uint16(p)
	if !ok || int32(role.Level) < box.MinimumLevel || !(slot >= 65 && slot <= 120 || slot >= 3 && slot <= 8) {
		return empty, nil, fmt.Errorf("invalid Odyssey box or slot")
	}
	u := characters.BoosterUse{Batch: boosterBatchPermit567(permits), Role: role.ID, Slot: slot, Template: id, Count: 1, Origin: fmt.Sprintf("odyssey-box:%d:%d:%d", role.ID, id, time.Now().UnixNano())}
	switch box.Kind {
	case "[booster selection]":
		u.Count = binary.LittleEndian.Uint32(p[2:])
		if !boosterBatchAllowed567(id, u.Count, permits) {
			return empty, nil, fmt.Errorf("invalid Odyssey selection quantity")
		}
		plan, err := odysseySelections(box.Source)
		if err != nil {
			return empty, nil, err
		}
		var g int
		var indices []int
		// Some clients use the plain C160 form for the one fixed set.
		if plan.mode == 0 && len(plan.groups) == 1 && len(p) == 8 && p[6] == 0 && p[7] == 0 {
			for j := range plan.groups[0].Rows {
				indices = append(indices, j)
			}
		} else {
			g, indices, err = plan.choices(p)
			if err != nil {
				return empty, nil, err
			}
		}
		group := plan.groups[g]
		for _, j := range indices {
			row := group.Rows[j]
			r, err := odysseyReward(t, eq, group.Group, uint32(row[0]), uint32(row[1]))
			if err != nil {
				return empty, nil, err
			}
			for _, batchPart := range boosterBatchChunks567(u.Count, permits) {
				for n := uint32(0); n < batchPart; n++ {
					u.Rewards = append(u.Rewards, r)
				}
			}
		}
	case "[booster]":
		_, count, err := decodeBoosterWithPermit567(p, permits)
		if err != nil {
			return empty, nil, err
		}
		if !boosterBatchAllowed567(id, count, permits) {
			return empty, nil, fmt.Errorf("invalid Odyssey box quantity")
		}
		rewards, err := odysseyFixed(box.Source, t, eq)
		if err != nil {
			return empty, nil, err
		}
		u.Count = count
		for _, batchPart := range boosterBatchChunks567(count, permits) {
			for i := uint32(0); i < batchPart; i++ {
				u.Rewards = append(u.Rewards, rewards...)
			}
		}
	default:
		return empty, nil, fmt.Errorf("unknown Odyssey container type")
	}
	return store.UseBooster(ctx, u)
}
