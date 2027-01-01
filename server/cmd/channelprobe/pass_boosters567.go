package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

type passBox567 struct {
	level       int32
	job, growth byte
	rewards     []characters.BoosterReward
	contracts   bool
}
type passBoosters567 struct{ boxes map[uint32]passBox567 }

// Bind the event reward tracks to their 10 distinct, fixed-content booster
// scripts. Both source versions have the same definitions for these boxes
// and the 13 child items. Selection boxes have their own choice decoder.
func loadPassBoosters567(events *pvf.Archive, tickets *catalog.UpgradeTicketCatalog, eq *catalog.PVFEquipmentLookup) (*passBoosters567, error) {
	if events == nil || events.Snapshot().Checksum != activitySource567 || tickets == nil || eq == nil {
		return nil, fmt.Errorf("missing 56.7 pass sources")
	}
	passes, err := catalog.LoadCharacterPasses567(events)
	if err != nil {
		return nil, err
	}
	m := &passBoosters567{boxes: map[uint32]passBox567{}}
	for _, p := range passes {
		for _, track := range p.Rewards {
			for _, reward := range track {
				id := reward.Template
				if prev, ok := m.boxes[id]; ok {
					// Shared boxes (including coin_general) are [all]. Only boxes
					// exclusive to one character's track retain a class restriction.
					if prev.job != byte(p.Job) {
						prev.job, prev.growth = 0, 0
						m.boxes[id] = prev
					}
					continue
				}
				item, ok := tickets.StackableDef(id)
				if !ok {
					return nil, fmt.Errorf("missing pass reward %d", id)
				}
				if item.Kind != "[booster]" {
					continue
				}
				box, err := parsePassBooster567(item, tickets, eq)
				if err != nil {
					return nil, fmt.Errorf("pass box %d: %w", id, err)
				}
				box.job, box.growth = byte(p.Job), byte(p.Growth)
				m.boxes[id] = box
			}
		}
	}
	if len(m.boxes) != 10 {
		return nil, fmt.Errorf("unexpected pass booster count %d", len(m.boxes))
	}
	return m, nil
}

func parsePassBooster567(item catalog.Item, t *catalog.UpgradeTicketCatalog, eq *catalog.PVFEquipmentLookup) (passBox567, error) {
	box := passBox567{level: item.MinimumLevel}
	jobs := catalog.SectionTokens(item.Source, "[usable job]")
	if len(jobs) != 1 || jobs[0].Text != "[all]" || item.MinimumLevel != 1 {
		return box, fmt.Errorf("invalid class or level constraint")
	}
	// 42 is priced at 20 NPC exchange materials with an account purchase cap.
	// [need material] belongs to ShopMaterialCost; do not charge that price a
	// second time when opening coins already delivered by the event.
	cost, err := catalog.ShopMaterialCost(item.Source)
	if err != nil {
		return box, err
	}
	if item.ID == 42 {
		rule := catalog.SectionTokens(item.Source, "[purchase limit]")
		if len(cost) != 1 || cost[0].Template != 10004866 || cost[0].Amount != 20 || len(rule) != 3 || rule[0].Text != "account" || rule[1].Text != "accumulate" || rule[2].Value != 10 {
			return box, fmt.Errorf("unexpected coin pricing")
		}
	} else if len(cost) > 0 {
		return box, fmt.Errorf("unexpected NPC price")
	}
	cells := item.Source.Cells
	for _, tag := range []string{"[booster material]", "[need material items]", "[sealing removal item]"} {
		if slices.ContainsFunc(cells, func(c pvf.Token) bool { return c.Type == 3 && c.Text == tag }) {
			return box, fmt.Errorf("unhandled opening cost %s", tag)
		}
	}
	start := slices.IndexFunc(cells, func(c pvf.Token) bool { return c.Type == 3 && c.Text == "[booster info]" })
	end := slices.IndexFunc(cells, func(c pvf.Token) bool { return c.Type == 3 && c.Text == "[/booster info]" })
	if start < 0 || end <= start+1 || (end-start-1)%6 != 0 {
		return box, fmt.Errorf("expected fixed rewards")
	}
	for i := start + 1; i < end; i += 6 {
		f := cells[i : i+6]
		tag := f[0].Text
		if f[0].Type != 3 || (tag != "[etc]" && tag != "[cera]" && tag != "[creature]") || f[5].Text != "[/"+tag[1:] || f[1].Type != 0 || f[1].Value != 1 || f[2].Type != 0 || f[2].Value < 1 || f[3].Type != 0 || f[3].Value <= 0 || f[4].Type != 0 || f[4].Value <= 0 {
			return box, fmt.Errorf("unsupported fixed group %s", tag)
		}
		id := uint32(f[2].Value)
		r := characters.BoosterReward{Template: id, Count: uint32(f[4].Value)}
		if child, ok := t.StackableDef(id); ok {
			// Two contract targets are [etc] in their own item scripts.
			// The account service table is authoritative at open time.
			if tag == "[creature]" || tag == "[cera]" && child.Kind != "[contract]" && child.Kind != "[etc]" {
				return box, fmt.Errorf("unresolved pass stackable %d", id)
			}
			lo, hi, ok := characters.StackableSlotRange(child.Kind)
			if !ok || r.Count > catalog.EffectiveStackLimit(child.StackLimit) {
				return box, fmt.Errorf("invalid pass reward placement %d", id)
			}
			box.contracts = box.contracts || tag == "[cera]"
			r.Stackable, r.SlotMin, r.SlotMax, r.StackLimit = true, lo, hi, child.StackLimit
		} else {
			def, ok := eq.Item(id)
			if !ok || r.Count != 1 || !characters.SupportedCreature(id, def.Kind) || (tag == "[creature]") != (def.Kind == "[creature]") || tag == "[cera]" {
				return box, fmt.Errorf("missing pet or artifact %d", id)
			}
			r.CreatureKind, r.Durability = def.Kind, def.Durability
		}
		box.rewards = append(box.rewards, r)
	}
	return box, nil
}

func (m *passBoosters567) hasBox(id uint32) bool { return m != nil && len(m.boxes[id].rewards) > 0 }
func (m *passBoosters567) isCreature(id uint32) bool {
	return m.hasBox(id) && m.boxes[id].rewards[0].CreatureKind != ""
}
func (m *passBoosters567) open(s *characters.Store, role characters.Role, slot uint16, id, count uint32, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	if !m.hasBox(id) || slot < 65 || slot > 120 || !boosterBatchAllowed567(id, count, permits) {
		return empty, nil, fmt.Errorf("invalid pass booster request")
	}
	box := m.boxes[id]
	if int32(role.Level) < box.level || box.job != 0 && (role.Profession != box.job || role.Growth != box.growth) {
		return empty, nil, characters.ErrPassRole567
	}
	if box.contracts {
		for _, r := range box.rewards {
			if !s.IsShopContract(r.Template) {
				return empty, nil, fmt.Errorf("unavailable account contract %d", r.Template)
			}
		}
	}
	u := characters.BoosterUse{Batch: boosterBatchPermit567(permits), Role: role.ID, Slot: slot, Template: id, Count: count, Origin: fmt.Sprintf("pass567:%d:%d", role.ID, time.Now().UnixNano())}
	for _, part := range boosterBatchChunks567(count, permits) {
		for _, r := range box.rewards {
			if r.Stackable {
				n := uint64(r.Count) * uint64(part)
				if n > uint64(^uint32(0)) {
					return empty, nil, fmt.Errorf("booster reward overflow")
				}
				r.Count = uint32(n)
				u.Rewards = append(u.Rewards, r)
			} else {
				for range part {
					u.Rewards = append(u.Rewards, r)
				}
			}
		}
	}
	return s.UseBooster(context.Background(), u)
}
