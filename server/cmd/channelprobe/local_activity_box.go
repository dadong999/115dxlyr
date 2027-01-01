package main

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"fmt"
	"time"
)

func openActivityBox(store *characters.Store, role characters.Role, slot uint16, count uint32, box catalog.Item, tickets *catalog.UpgradeTicketCatalog, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	if box.ID == 490044734 && role.Profession == 17 {
		return empty, nil, fmt.Errorf("this event outfit excludes imperial knight")
	}
	lo, hi, ok := characters.StackableSlotRange("[booster]")
	if !ok || slot < lo || slot > hi || !boosterBatchAllowed567(box.ID, count, permits) || tickets == nil || !tickets.Source.PermanentItems || box.Kind != "[booster]" || int32(role.Level) < box.MinimumLevel {
		return empty, nil, fmt.Errorf("invalid activity box request")
	}
	titles := map[uint32]uint32{490044387: 400331131, 490044451: 400331132, 490041637: 400330860}
	if title, ok := titles[box.ID]; ok {
		row := catalog.SectionTokens(box.Source, "[equipment]")
		if count != 1 || len(row) != 4 || row[0].Value != 1 || uint32(row[1].Value) != title || row[2].Value != 1000 || row[3].Value != 1 {
			return empty, nil, fmt.Errorf("invalid activity title box")
		}
		if _, err := tickets.EquipmentScript(title); err != nil {
			return empty, nil, err
		}
		return store.UseBooster(context.Background(), characters.BoosterUse{Batch: boosterBatchPermit567(permits),
			Origin: fmt.Sprintf("activity-title:%d:%d", role.ID, time.Now().UnixNano()), Role: role.ID, Template: box.ID, Count: 1, Slot: slot,
			Rewards: []characters.BoosterReward{{Template: title, Count: 1}},
		})
	}
	groups, err := catalog.ActivityBoosterGroups(box.Source)
	if err != nil {
		return empty, nil, err
	}
	return openStackableGroups(store, role, slot, count, tickets, box, groups, permits...)
}
