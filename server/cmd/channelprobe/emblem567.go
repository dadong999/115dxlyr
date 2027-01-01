package main

import (
	"context"
	"encoding/binary"
	"fmt"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// Always use the actor encoded in the outgoing profile. During initial entry
// and role switches the session's selected pointer may still refer to another
// character. Only the identical, owned role ID is queried by Emblems567.
func withEmblems567(store *characters.Store, body []byte, syms ...[]byte) ([]byte, error) {
	var symbols []byte
	if len(syms) > 0 {
		symbols = syms[0]
	}
	if store == nil || !gamewire.IsEntry565ActorBasic(body) {
		return nil, fmt.Errorf("invalid star profile")
	}
	owner := binary.LittleEndian.Uint16(body[183:])
	if owner == 0 || owner == 65535 {
		return nil, fmt.Errorf("invalid star owner")
	}
	board, err := store.Emblems567(context.Background(), int64(owner))
	if err != nil {
		return nil, err
	}
	return gamewire.WithActorEmblemsAndSymbols567(body, board, symbols)
}

type emblemReceipt567 struct {
	role int64
	seq  uint16
	req  characters.EmblemChange567
}
type emblemSession567 struct {
	receipts [64]emblemReceipt567
	next     int
}

// Sequence numbers are local to this connection and wrap at 16 bits.
// The persistent slot comparison also protects fresh-sequence duplicates.
func (s *emblemSession567) apply(store *characters.Store, role int64, tickets *catalog.UpgradeTicketCatalog, r characters.EmblemChange567, seq uint16) (bool, error) {
	if role <= 0 || store == nil || tickets == nil {
		return false, fmt.Errorf("missing star owner or data")
	}
	receipt := emblemReceipt567{role, seq, r}
	for _, old := range s.receipts {
		if old.role == role && old.seq == seq {
			if old != receipt {
				return false, fmt.Errorf("conflicting emblem sequence")
			}
			return true, nil
		}
	}
	if err := store.ExchangeEmblem567(context.Background(), role, r, tickets.StackableDef); err != nil {
		return false, err
	}
	s.receipts[s.next] = receipt
	s.next = (s.next + 1) % len(s.receipts)
	return false, nil
}

// Reuse the source handler's full-bag resynchronization route: inventory,
// then actor appearance and detail, then the result. A rejected exchange
// must also restore the real slots instead of leaving a pending local drag.
func (s *emblemSession567) handleEmblem567(store *characters.Store, role characters.Role, tickets *catalog.UpgradeTicketCatalog, p []byte, seq uint16, town bool, send func(byte, uint16, []byte) error, refresh func(string, []characters.Item, int64, bool) bool, event func(map[string]any)) bool {
	r, err := gamewire.DecodeEmblem567(p)
	replay := false
	if !town {
		err = fmt.Errorf("star change requires town")
	}
	if err == nil {
		replay, err = s.apply(store, role.ID, tickets, r, seq)
	}
	log := map[string]any{"kind": "emblem567_applied", "role": role.ID, "sequence": seq, "group": r.Group, "slot": r.Slot, "bag_slot": r.BagSlot, "item": r.Template, "previous": r.Previous, "replayed": replay}
	if err != nil {
		log["kind"] = "emblem567_rejected"
		log["error"] = err.Error()
	}
	event(log)
	if town {
		ctx := context.Background()
		items, itemsErr := store.Items(ctx, role.ID)
		if itemsErr == nil {
			gold, goldErr := store.Gold(ctx, role.ID)
			if goldErr == nil {
				if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
					return false
				}
			} else {
				event(map[string]any{"kind": "emblem567_bag_error", "role": role.ID, "error": goldErr.Error()})
			}
			basic, basicErr := gamewire.UserInfoBasic565WithEquipment(uint16(role.ID), role.Name, role.Profession, role.PackedGrowth(), role.Level, items)
			if basicErr == nil {
				if send(0, 2, basic) != nil || !refresh("emblem567", items, role.ID, true) {
					return false
				}
			} else {
				event(map[string]any{"kind": "emblem567_profile_error", "role": role.ID, "error": basicErr.Error()})
			}
		} else {
			event(map[string]any{"kind": "emblem567_bag_error", "role": role.ID, "error": itemsErr.Error()})
		}
	}
	return send(1, 2407, gamewire.EmblemReply567(r, err == nil)) == nil
}
