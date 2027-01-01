package main

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
	"fmt"
	"time"
)

// Resolve a finite native recovery script, not a generic item-name heuristic.
// Unsupported C44 operations remain on their established specialist routes.
func finiteRecoveryCandidate567(raw []byte, lookup func(uint32) (catalog.Item, bool)) (catalog.ShopMedicine, bool) {
	if len(raw) != 16 || lookup == nil {
		return catalog.ShopMedicine{}, false
	}
	id := binary.LittleEndian.Uint32(raw[7:])
	it, ok := lookup(id)
	if !ok || !it.Stackable || it.Kind != "[waste]" {
		return catalog.ShopMedicine{}, false
	}
	rule, e := catalog.ParseVaultRecovery567(id, it.Source)
	return rule, e == nil
}

func nativeRecoveryPackets567(store *characters.Store, role int64, raw []byte, rule catalog.ShopMedicine, key string, allowed bool, now time.Time, use ...characters.NightmareRecoveryUse) ([]entryPacket, error) {
	if !allowed {
		return nil, fmt.Errorf("recovery not allowed in current scene")
	}
	ctx := context.Background()
	outcome, e := store.UseVaultRecovery567(ctx, role, key, raw, rule, now, use...)
	if e != nil {
		return nil, e
	}
	out := []entryPacket{{"native_finite_recovery_used", 1, 44, outcome.Response}}
	if !outcome.Replayed {
		row := gamewire.StoredItemRecord(outcome.Item)
		if outcome.Item.Quantity == 0 {
			row = gamewire.EmptyItemRecord(outcome.Item.Slot)
		}
		out = append(out, entryPacket{"native_finite_recovery_quantity", 0, 14, gamewire.ItemList(outcome.Item.Space, []gamewire.ItemRecord{row}, false)})
	}
	// Always use authoritative current snapshot on replay, including if the
	// old source has been moved; never re-send a stale absolute count.
	if characters.IsVaultSpace(raw[2]) {
		if page, e := store.VaultPage(ctx, role, raw[2]); e == nil {
			out = append(out, entryPacket{"native_finite_recovery_vault", 0, 13, gamewire.VaultListCN(page)})
		}
	} else if outcome.Replayed {
		if rows, e := store.Items(ctx, role); e == nil {
			if gold, e := store.Gold(ctx, role); e == nil {
				out = append(out, entryPacket{"native_finite_recovery_bag", 0, 13, gamewire.MainInventorySnapshot(rows, gold)})
			}
		}
	}
	return out, nil
}
