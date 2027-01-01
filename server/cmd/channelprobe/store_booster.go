package main

import (
	"context"
	"fmt"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

// Seven top-level shop bags and their six weighted sub-boxes in the CN
// permanent catalog. Keep unrelated event and dungeon boxes on their
// existing handlers. The reward lists, counts and weights come from PVF.
func storeBooster(template uint32) bool {
	if heldBooster(template) {
		return true
	}
	switch template {
	case 490706836, 490710156, 490710157, 490711400, 490714044, 490714045, 490714052,
		490710173, 490710174, 490710175, 490714046, 490714047, 490714048:
		return true
	}
	return false
}

func storeBoosterAllowsDungeon(template uint32) bool {
	return template >= 490714044 && template <= 490714048
}

func storeBoosterExcludesRaid(template uint32) bool {
	switch template {
	case 490710156, 490710157, 490711400, 490714052, 490710174, 490710175:
		return true
	}
	return false
}

func storeBoosterReward(tickets *catalog.UpgradeTicketCatalog, source uint32, entry catalog.BoosterEntry) (characters.BoosterReward, error) {
	id := entry.Template
	reward, ok := tickets.StackableDef(id)
	// 56.5.15 names medal.stk as 决斗币. Only the validated Arena S9
	// gift may use this otherwise reserved template in the local box path.
	arenaMedal := source == 490044318 && id == 2 && entry.Count == 20 &&
		reward.Source.Path == "stackable/medal.stk" && reward.Kind == "[etc]"
	if !ok || !reward.Stackable || reward.ID != id || (id == 2 && !arenaMedal) || id == source || entry.Count > catalog.EffectiveStackLimit(reward.StackLimit) {
		return characters.BoosterReward{}, fmt.Errorf("invalid shop booster reward %d", id)
	}
	first, last, ok := characters.StackableSlotRange(reward.Kind)
	if !ok {
		return characters.BoosterReward{}, fmt.Errorf("shop booster reward %d has no bag page", id)
	}
	return characters.BoosterReward{
		Template: id, Count: entry.Count, Stackable: true, StackLimit: reward.StackLimit,
		SlotMin: first, SlotMax: last,
	}, nil
}

func openStoreBooster(store *characters.Store, role characters.Role, slot uint16, template, count uint32, tickets *catalog.UpgradeTicketCatalog, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	first, last, _ := characters.StackableSlotRange("[booster]")
	if store == nil || role.ID <= 0 || slot < first || slot > last || !storeBooster(template) ||
		tickets == nil || !permanentItems || !tickets.Source.PermanentItems {
		return empty, nil, fmt.Errorf("shop booster unavailable")
	}
	if !boosterBatchAllowed567(template, count, permits) {
		return empty, nil, fmt.Errorf("invalid box batch count")
	}
	box, ok := tickets.StackableDef(template)
	if !ok || box.Kind != "[booster]" || int32(role.Level) < box.MinimumLevel {
		return empty, nil, fmt.Errorf("shop booster missing or minimum level not reached")
	}
	if heldBooster(template) {
		return openHeldBooster(store, role, slot, count, box, tickets, permits...)
	}
	groups, err := catalog.StoreBoosterGroups(box.Source)
	if err != nil {
		return empty, nil, err
	}
	return openStackableGroups(store, role, slot, count, tickets, box, groups, permits...)
}

func openStackableGroups(store *characters.Store, role characters.Role, slot uint16, count uint32, tickets *catalog.UpgradeTicketCatalog, box catalog.Item, groups [][]catalog.BoosterEntry, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	template := box.ID
	if !boosterBatchAllowed567(template, count, permits) {
		return empty, nil, fmt.Errorf("invalid box batch count")
	}
	// Resolve the complete pool before rolling. A damaged entry must not
	// skew the odds by allowing only the other outcomes to commit.
	grants := make(map[catalog.BoosterEntry]characters.BoosterReward)
	cera := len(catalog.SectionTokens(box.Source, "[cera]")) > 0
	for _, group := range groups {
		for _, entry := range group {
			if entry.Weight == 0 {
				continue
			}
			if cera && !store.IsShopContract(entry.Template) {
				// CN attendance boxes also use [cera] for physical Kaleido
				// Boxes. Verify the child's identity before allowing bag delivery.
				// An unknown premium service must still fail before consumption.
				child, ok := tickets.StackableDef(entry.Template)
				if !ok || child.ID != 15 || child.Kind != "[etc]" || child.Source.Path != "stackable/cash/box_kaleido.stk" {
					return empty, nil, fmt.Errorf("shop contract %d is absent from the catalog", entry.Template)
				}
			}
			reward, err := storeBoosterReward(tickets, template, entry)
			if err != nil {
				return empty, nil, err
			}
			grants[entry] = reward
		}
	}
	rewards := make([]characters.BoosterReward, 0, len(groups)*int(count))
	for _, batchPart := range boosterBatchChunks567(count, permits) {
		for n := uint32(0); n < batchPart; n++ {
			for _, group := range groups {
				entry, err := rollBooster(group)
				if err != nil {
					return empty, nil, err
				}
				rewards = append(rewards, grants[entry])
			}
		}
	}
	return store.UseBooster(context.Background(), characters.BoosterUse{Batch: boosterBatchPermit567(permits),
		Role: role.ID, Slot: slot, Template: template, Count: count, Rewards: rewards,
	})
}
