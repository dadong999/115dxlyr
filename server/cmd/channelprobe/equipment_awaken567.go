package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
)

func processAwaken567(ctx context.Context, store *characters.Store, role characters.Role, eq *catalog.PVFEquipmentLookup, rules catalog.EquipmentAwaken567, raw []byte, seq uint16, session string) (characters.EnhanceResult, error) {
	var zero characters.EnhanceResult
	req, err := gamewire.DecodeAwaken567(raw)
	if err != nil {
		return zero, err
	}
	if eq == nil {
		return zero, fmt.Errorf("awakening equipment source unavailable")
	}
	// The 16-bit command sequence restarts on login. Scope the receipt
	// to the connection and compare the payload separately on retries.
	if session == "" {
		return zero, fmt.Errorf("missing awakening session")
	}
	key := fmt.Sprintf("utility:%d:2259:%s:%d", role.ID, session, seq)
	digest := sha256.Sum256(raw)
	hash := digest[:]
	if resp, found, err := store.LookupItemUseReplay(ctx, role.ID, key, hash); err != nil || found {
		return characters.EnhanceResult{Response: resp, Replayed: found}, err
	}
	list, err := store.Items(ctx, role.ID)
	if err != nil {
		return zero, err
	}
	target, ok := findSlotItem(list, req.Space, req.Slot)
	if !ok || target.ID <= 0 || len(target.State) != 212 || target.State[13] != 0 || target.State[109] != 0 {
		return zero, fmt.Errorf("invalid owned awakening equipment")
	}
	source, ok := eq.Item(target.Template)
	if !ok {
		return zero, fmt.Errorf("unknown awakening template")
	}
	if req.Reset {
		state := bytes.Clone(target.State)
		state[197] = 0
		return store.CommitEquipUtility567(ctx, characters.EquipUtilityCommit567{
			Role: role.ID, Key: key, Hash: hash, Response: []byte{1, 0, 0, 0, 0, 0, 0, 0},
			Mode: "awake-reset", AwakenRules: rules,
			Changes: []characters.EquipUtilityChange567{{Before: target, NewDurability: target.Durability, State: state}},
		})
	}
	quote, err := rules.Quote(target.Template, target.State[197], req.Group)
	if err != nil {
		return zero, err
	}
	state := bytes.Clone(target.State)
	if target.State[197] < quote.Maximum {
		if req.Result != target.Template {
			return zero, fmt.Errorf("invalid intermediate awakening result")
		}
		state[197]++
	} else {
		if !slices.Contains(quote.Upgrades, req.Result) {
			return zero, fmt.Errorf("unlisted awakening promotion")
		}
		result, ok := eq.Item(req.Result)
		if !ok || result.Kind != source.Kind || result.MinimumLevel > int32(role.Level) {
			return zero, fmt.Errorf("invalid awakening result part or level")
		}
		// A worn promotion has new source job/part rules; require bag promotion
		// until the current native equip-placement evidence is verified.
		if target.Space == 3 {
			return zero, fmt.Errorf("move to bag before candidate promotion")
		}
		binary.LittleEndian.PutUint32(state[2:6], req.Result)
		state[197] = 0
		state[123] &= 0xcf
	}
	gold, err := store.Gold(ctx, role.ID)
	if err != nil {
		return zero, err
	}
	if gold < quote.Cost[0] {
		return zero, fmt.Errorf("insufficient awakening gold")
	}
	var mats []characters.StackableDelta
	var shared []characters.EquipUtilitySharedDelta567
	var event []characters.EquipUtilityEventDelta567
	for item, amount := range quote.Cost {
		if item == 0 || amount == 0 {
			continue
		}
		if slot, ok := catalog.SharedMaterialSlot(item); ok {
			// Read the same per-account ledger used by the material display.
			// A native owner with zero stock never falls back to a legacy copy.
			balances, err := store.SharedMaterialsCN(ctx, role.ID)
			if err != nil {
				return zero, err
			}
			before := balances[slot-characters.FirstSharedMaterialSlotCN]
			if before < amount {
				return zero, fmt.Errorf("insufficient shared awakening material")
			}
			shared = append(shared, characters.EquipUtilitySharedDelta567{Template: item, Before: before, Cost: amount})
			continue
		}
		if item == catalog.RadiantSoul567 {
			eventRows, _, err := store.EventAccountInventory567(ctx, role.ID)
			if err != nil {
				return zero, err
			}
			for _, row := range eventRows {
				if row.Space != characters.EventAccountInventorySpace567 || row.Template != item || row.Quantity == 0 {
					continue
				}
				n := min(amount, row.Quantity)
				event = append(event, characters.EquipUtilityEventDelta567{Template: item, Before: row.Quantity, Cost: n, Slot: row.Slot, State: row.State})
				amount -= n
				break
			}
		}
		for _, row := range list {
			if row.ID != 0 || row.Space != 0 || row.Template != item || row.Slot < 3 || row.Quantity == 0 {
				continue
			}
			n := min(row.Quantity, amount)
			if n != 0 {
				mats = append(mats, characters.StackableDelta{Slot: row.Slot, Template: item, Before: row.Quantity, After: row.Quantity - n})
				amount -= n
			}
		}
		if amount != 0 {
			return zero, fmt.Errorf("insufficient awakening material %d, missing %d", item, amount)
		}
	}
	return store.CommitEquipUtility567(ctx, characters.EquipUtilityCommit567{Role: role.ID, Key: key, Hash: hash, Response: []byte{1, 0, 0, 0, 0, 0, 0, 0}, Mode: "awake", Changes: []characters.EquipUtilityChange567{{Before: target, NewDurability: target.Durability, ResultTemplate: req.Result, State: state}}, Materials: mats, Shared: shared, Event: event, GoldBefore: gold, GoldCost: quote.Cost[0]})
}

// Equipment utility failures use the native S2259 all-zero result plus the
// same user-readable equipment notice as the historical C# handler.
func awakenFailureNotice567(err error) string {
	if err == nil {
		return ""
	}
	if strings.Contains(err.Error(), "insufficient") {
		return "调适/升品所需材料或金币不足，请补充后重试。"
	}
	return "调适/升品未完成，请确认装备和材料后重试。"
}
