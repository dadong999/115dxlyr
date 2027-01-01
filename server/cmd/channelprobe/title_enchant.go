package main

import (
	"context"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

type titleEnchantKey struct {
	role int64
	seq  uint16
	req  gamewire.TitleEnchantRequest
}

// CN can reuse the same sequence and slots for successive rerolls. Retain
// the original timestamp for a full second, including across UTC boundaries.
type titleEnchantSession map[titleEnchantKey]time.Time

func (s titleEnchantSession) apply(store *characters.Store, rules *catalog.TitleEnchant, ordinary *catalog.OrdinaryEnchant, starter catalog.Starter,
	role characters.Role, base string, seq uint16, plain []byte, now time.Time, ready bool) (gamewire.TitleEnchantRequest, []byte, bool, error) {
	req, err := gamewire.DecodeTitleEnchant(plain)
	if err != nil {
		return req, gamewire.TitleEnchantFailure(), false, err
	}
	pet := characters.CreatureAddress(req.TargetSpace, req.TargetSlot)
	if !ready || (rules == nil && ordinary == nil) || pet && ordinary == nil {
		return req, gamewire.TitleEnchantFailure(), false, fmt.Errorf("enchantment requires supported equipment in town")
	}
	prof, err := starter.Profession(role.Profession)
	if err != nil {
		return req, gamewire.TitleEnchantFailure(), false, err
	}
	for k, t := range s {
		if now.Sub(t) >= time.Second {
			delete(s, k)
		}
	}
	k := titleEnchantKey{role.ID, seq, req}
	at, exists := s[k]
	if !exists {
		at = now
	}
	key := fmt.Sprintf("title272:%s:%d:%d:%d:%d:%d", base, seq, req.SourceSlot, req.TargetSpace, req.TargetSlot, at.UnixNano())
	// Both bead types use C272. Choose the rule from the actual stack
	// inside the same transaction that consumes it, including title targets.
	result, replay, err := store.EnchantEquipment(context.Background(), role.ID, key, plain, req.SourceSlot, req.TargetSpace, req.TargetSlot,
		func(bead, target uint32, tier byte) (characters.EnchantResult, error) {
			if ordinary != nil && ordinary.IsBead(bead) {
				if req.TargetSpace == 3 && !pet && itemByTemplate != nil {
					eq, ok := itemByTemplate(target)
					if !ok || characters.BodySlots[eq.Kind] != req.TargetSlot {
						return characters.EnchantResult{}, fmt.Errorf("enchantment target does not match worn slot")
					}
				}
				card, err := ordinary.Roll(bead, target, tier, role.Profession, role.Growth, role.Level, prof.Job)
				return characters.EnchantResult{Card: card, Tier: tier, Title: ordinary.IsTitle(target)}, err
			}
			if pet || rules == nil {
				return characters.EnchantResult{}, fmt.Errorf("unknown enchant bead")
			}
			pool, index, err := rules.Roll(bead, target, prof.Job, role.Level)
			return characters.EnchantResult{Pool: pool, Index: index}, err
		})
	if err != nil {
		return req, gamewire.TitleEnchantFailure(), false, err
	}
	s[k] = at
	if result.Card != 0 {
		return req, gamewire.OrdinaryEnchantSuccess(req), replay, nil
	}
	return req, gamewire.TitleEnchantSuccess(req, result.Pool, result.Index), replay, nil
}

// Always use the current inventory for N14, even for a repeated receipt.
// The last bead disappears entirely from stackable_items.
func titleSlotUpdates(req gamewire.TitleEnchantRequest, items []characters.Item) []gamewire.RaidPacket {
	update := func(space byte, slot uint16) gamewire.RaidPacket {
		row := gamewire.EmptyItemRecord(slot)
		for _, it := range items {
			if it.Space == space && it.Slot == slot {
				row = gamewire.StoredItemRecord(it)
				break
			}
		}
		return gamewire.RaidPacket{ID: 14, Body: gamewire.SpaceItemUpdate(space, []gamewire.SpaceRow{{Record: row}})}
	}
	return []gamewire.RaidPacket{update(req.TargetSpace, req.TargetSlot), update(0, req.SourceSlot)}
}
