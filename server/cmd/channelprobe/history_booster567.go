package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

type historyBooster567 struct {
	catalog.HistoryBooster567
	minLevel  int32
	rewards   map[catalog.BoosterEntry]characters.BoosterReward
	selection []uint32
}

type historyBoosters567 map[uint32]*historyBooster567

func (h historyBoosters567) choices() []uint32 {
	var ids []uint32
	for _, box := range h {
		ids = append(ids, box.selection...)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func loadHistoryBoosters567(products map[uint32]catalog.HistoryProduct567, tickets *catalog.UpgradeTicketCatalog, eq *catalog.PVFEquipmentLookup) (historyBoosters567, error) {
	if tickets == nil || !tickets.Source.PermanentItems || eq == nil {
		return nil, fmt.Errorf("historical gift catalog unavailable")
	}
	out := historyBoosters567{}
	for commodity, p := range products {
		if p.Kind != "[booster]" {
			continue
		}
		id := p.ItemID
		def, ok := tickets.StackableDef(id)
		if !p.Grantable567() || commodity != p.CommodityID || !ok || def.ID != id || def.Kind != p.Kind || out[id] != nil {
			return nil, fmt.Errorf("unverified historical booster %d", id)
		}
		rule, err := catalog.ParseHistoryBooster567(def.Source)
		if err != nil {
			return nil, fmt.Errorf("historical booster %d: %w", id, err)
		}
		b := &historyBooster567{HistoryBooster567: rule, minLevel: def.MinimumLevel, rewards: map[catalog.BoosterEntry]characters.BoosterReward{}}
		for _, pool := range rule.Pools {
			for _, entry := range pool {
				if entry.Weight == 0 {
					continue
				}
				r, selectable, e := historyBoosterReward567(id, entry, tickets, eq)
				if e != nil {
					return nil, fmt.Errorf("historical booster %d reward %d: %w", id, entry.Template, e)
				}
				r.CheckAlreadyOwn = rule.CheckOwned
				b.rewards[entry] = r
				if selectable {
					b.selection = append(b.selection, entry.Template)
				}
			}
		}
		out[id] = b
	}
	return out, nil
}

// The group tag is not the destination bag. Some [etc] pools give
// titles, avatars or pets, and [stackable] pools can contain titles.
func historyBoosterReward567(id uint32, e catalog.BoosterEntry, t *catalog.UpgradeTicketCatalog, eq *catalog.PVFEquipmentLookup) (characters.BoosterReward, bool, error) {
	var r characters.BoosterReward
	if e.Template <= 2 || id == e.Template || e.Count == 0 {
		return r, false, fmt.Errorf("invalid reward")
	}
	if stack, ok := t.StackableDef(e.Template); ok {
		r, err := storeBoosterReward(t, id, e)
		return r, stack.Kind == "[booster selection]", err
	}
	def, ok := eq.Item(e.Template)
	if !ok || def.Stackable || def.ID != e.Template || e.Count != 1 {
		return r, false, fmt.Errorf("unresolved individual reward")
	}
	r.Template, r.Count, r.Durability = e.Template, 1, def.Durability
	switch {
	case def.Kind == "[title name]":
	case def.Kind == "[aurora avatar]":
		options, err := eq.AvatarOptions(def)
		if err != nil || len(options) != 1 {
			return r, false, fmt.Errorf("aura requires a separate selection")
		}
		r.Avatar, r.Durability = true, options[0]
	case characters.SupportedCreature(e.Template, def.Kind):
		r.CreatureKind = def.Kind
	default:
		return r, false, fmt.Errorf("unsupported equipment %s", def.Kind)
	}
	return r, false, nil
}

func (h historyBoosters567) open(store *characters.Store, role characters.Role, slot uint16, id, count uint32, raid bool, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	b := h[id]
	lo, hi, _ := characters.StackableSlotRange("[booster]")
	if b == nil || store == nil || role.ID <= 0 || slot < lo || slot > hi || !boosterBatchAllowed567(id, count, permits) || raid && b.NoRaid || int32(role.Level) < b.minLevel {
		return empty, nil, fmt.Errorf("invalid historical booster request")
	}
	// Only these three professions have specific eligibility in this catalog.
	job := map[byte]string{2: "[gunner]", 3: "[mage]", 5: "[at gunner]"}[role.Profession]
	if !slices.Contains(b.Jobs, "[all]") && !slices.Contains(b.Jobs, job) {
		return empty, nil, fmt.Errorf("当前职业无法开启此礼盒")
	}
	cost := uint64(b.MaterialCount) * uint64(count)
	if cost > uint64(^uint32(0)) {
		return empty, nil, fmt.Errorf("booster material overflow")
	}
	use := characters.BoosterUse{Batch: boosterBatchPermit567(permits),
		Role: role.ID, Slot: slot, Template: id, Count: count, Material: b.Material, MaterialCount: uint32(cost),
		Origin: fmt.Sprintf("history567:%d:%d:%d", role.ID, id, time.Now().UnixNano()),
	}
	for _, batchPart := range boosterBatchChunks567(count, permits) {
		for n := uint32(0); n < batchPart; n++ {
			for _, pool := range b.Pools {
				pick, err := rollBooster(pool)
				if err != nil {
					return empty, nil, err
				}
				reward, ok := b.rewards[pick]
				if !ok {
					return empty, nil, fmt.Errorf("missing historical booster reward")
				}
				use.Rewards = append(use.Rewards, reward)
			}
		}
	}
	return store.UseBooster(context.Background(), use)
}
