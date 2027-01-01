package main

import (
	"context"
	"fmt"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
)

func configureCreatureGrowth(store *characters.Store, archive *pvf.Archive) error {
	tokens, err := archive.Tokens("creature/exptable.tbl")
	if err != nil {
		return err
	}
	levels := make([]uint32, 0, len(tokens))
	for _, v := range tokens {
		if v.Type == 3 {
			continue
		}
		if v.Type != 0 || v.Value <= 0 {
			return fmt.Errorf("invalid creature experience row %d", len(levels))
		}
		levels = append(levels, uint32(v.Value))
	}
	return store.SetCreatureThresholds(levels)
}

// A fatigue notification can be a replay or a recovery. It only reads
// committed growth, never grants XP in the packet writer.
func activeCreatureGrowth(store *characters.Store, role int64) ([]byte, error) {
	it, err := store.ActiveCreature(context.Background(), role)
	if err != nil || it.Creature == nil {
		return nil, err
	}
	return gamewire.CreatureGrowth([]characters.Item{it})
}

// Register the creature instances before exposing any inventory record
// referring to them. Space 7 has its own snapshot even when every pet is worn.
func creatureSnapshot(items []characters.Item) ([]gamewire.RaidPacket, error) {
	for _, i := range items {
		if !characters.CreatureAddress(i.Space, i.Slot) {
			continue
		}
		lists, err := gamewire.CreatureLists(items)
		if err != nil {
			return nil, err
		}
		bag, err := gamewire.CreatureInventory(items)
		if err != nil {
			return nil, err
		}
		out := make([]gamewire.RaidPacket, 0, len(lists)+1)
		for _, b := range lists {
			out = append(out, gamewire.RaidPacket{ID: 105, Body: b})
		}
		return append(out, gamewire.RaidPacket{ID: 13, Body: bag}), nil
	}
	return nil, nil
}

func creatureSlotRecord(items []characters.Item, space byte, slot uint16) gamewire.RaidPacket {
	row := gamewire.EmptyItemRecord(slot)
	for _, it := range items {
		if it.Space == space && it.Slot == slot {
			row = gamewire.StoredItemRecord(it)
			break
		}
	}
	return gamewire.RaidPacket{ID: 14, Body: gamewire.ItemList(space, []gamewire.ItemRecord{row}, false)}
}

// The acknowledgement uses the original client endpoints, including when
// the empty slot is sent first. All other rows come from the committed store.
func creatureMovePackets(r characters.Role, move characters.BagMove, items []characters.Item, entry []byte, trees [2][]gamewire.Skill, xp uint64) ([]gamewire.RaidPacket, error) {
	out := []gamewire.RaidPacket{
		{Kind: 1, ID: 19, Body: gamewire.ItemMoveAck(move.FromSpace, move.FromSlot, move.ToSpace, move.ToSlot)},
		creatureSlotRecord(items, move.FromSpace, move.FromSlot),
		creatureSlotRecord(items, move.ToSpace, move.ToSlot),
	}
	if move.FromSpace != 3 && move.ToSpace != 3 {
		return out, nil
	}
	basic, err := gamewire.UserInfoBasic565WithEquipment(uint16(r.ID), r.Name, r.Profession, r.PackedGrowth(), r.Level, items)
	if err != nil {
		return nil, err
	}
	visual, err := avatarVisualRefreshPackets(r, items, entry, trees, xp)
	if err != nil {
		return nil, err
	}
	out = append(out, gamewire.RaidPacket{ID: 2, Body: basic})
	for _, p := range visual {
		out = append(out, gamewire.RaidPacket{ID: p.ID, Kind: p.Kind, Body: p.Body})
	}
	growth, err := gamewire.CreatureGrowth(items)
	if err != nil {
		return nil, err
	}
	if len(growth) > 0 {
		out = append(out, gamewire.RaidPacket{ID: 102, Body: growth})
	}
	return out, nil
}

// Return committed=true even if constructing the refresh failed. Sending a
// move refusal after commit would leave the client holding the wrong source.
func moveCreatureCN(store *characters.Store, r characters.Role, move characters.BagMove, entry []byte, trees [2][]gamewire.Skill) (packets []gamewire.RaidPacket, fame uint32, committed bool, err error) {
	if !gamewire.IsEntry565ActorDetail(entry) || itemByTemplate == nil {
		return nil, 0, false, fmt.Errorf("creature move before role setup")
	}
	ctx := context.Background()
	xp, err := store.TotalExperience(ctx, r.ID)
	if err != nil {
		return nil, 0, false, err
	}
	if err = store.MoveCreature(ctx, r.ID, move, itemByTemplate); err != nil {
		return nil, 0, false, err
	}
	items, err := store.Items(ctx, r.ID)
	if err != nil {
		return nil, 0, true, err
	}
	fame, _ = roleFame567(store, r.ID, items, r.Level)
	r.Fame = fame
	packets, err = creatureMovePackets(r, move, items, entry, trees, xp)
	return packets, fame, true, err
}
