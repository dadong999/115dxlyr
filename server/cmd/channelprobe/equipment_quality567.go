package main

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

var errAlreadySuperior567 = errors.New("装备已是最上级 100%，未消耗调整箱。")

// C81 uses a single transaction for ordinary and fixed quality boxes.
// Vault and resealing requests are separate operations.
func processEquipmentQuality567(ctx context.Context, store *characters.Store, role characters.Role, gear *catalog.PVFEquipmentLookup, items *catalog.UpgradeTicketCatalog, body []byte, seq uint16, town bool) ([]entryPacket, error) {
	q, e := gamewire.DecodeEquipmentQuality81(body)
	if e != nil {
		return nil, e
	}
	if store == nil || gear == nil || items == nil || role.ID <= 0 || !town {
		return nil, fmt.Errorf("quality adjustment requires confirmed town and source")
	}
	if q.Mode != 0 || q.UseVault != 0 || q.TargetSpace != 0 && q.TargetSpace != 3 || q.BoxSlot < 3 || q.BoxSlot > 120 {
		return nil, fmt.Errorf("vault or alternate C81 mode unverified")
	}
	key, hash := utilityIdentity567(role.ID, 81, seq, body)
	reply, found, e := store.LookupItemUseReplay(ctx, role.ID, key, hash)
	if e != nil {
		return nil, e
	}
	list, e := store.Items(ctx, role.ID)
	if e != nil {
		return nil, e
	}
	target, ok := findSlotItem(list, q.TargetSpace, q.TargetSlot)
	if !ok || target.ID <= 0 || target.Template != q.TargetTemplate || target.Quantity != 0 || target.Creature != nil ||
		q.TargetSpace == 0 && (q.TargetSlot < 9 || q.TargetSlot > 64) {
		return nil, fmt.Errorf("quality target changed")
	}
	if !found {
		box, ok := findSlotItem(list, 0, q.BoxSlot)
		if !ok || box.ID != 0 || box.Quantity == 0 || q.BoxTemplate != 0 && q.BoxTemplate != box.Template {
			return nil, fmt.Errorf("quality material missing")
		}
		def, ok := gear.Item(target.Template)
		if !ok {
			return nil, fmt.Errorf("quality target source absent")
		}
		script, e := items.StackableScript(box.Template)
		if e != nil {
			return nil, e
		}
		rule, e := catalog.ParseKaleido567(box.Template, script)
		if e != nil {
			return nil, e
		}
		job, e := items.SelectionProfessionJob(role.Profession)
		if e != nil {
			return nil, e
		}
		if e = rule.RequireTarget(def, job, role.Level); e != nil {
			return nil, e
		}
		if q.TargetSpace == 3 && characters.BodySlots[def.Kind] != q.TargetSlot {
			return nil, fmt.Errorf("quality target does not match equipped slot")
		}
		if len(target.State) == 212 && (target.State[13] != 0 || target.State[96] != 0 || target.State[109] != 0 || target.State[19] > 4) {
			return nil, fmt.Errorf("quality target locked or sealed")
		}
		var old uint32
		if len(target.State) == 212 {
			old = binary.LittleEndian.Uint32(target.State[6:])
		}
		if rule.Min == 100 && old == catalog.MaxSuperiorQualitySeed567 {
			return nil, errAlreadySuperior567
		}
		seed, e := catalog.RollQualitySeed567(rule.Min, rule.Max, old, nil)
		if e != nil {
			return nil, e
		}
		reply = gamewire.EquipmentQualitySuccess81(q.BoxSlot, box.Quantity-1)
		result, e := store.CommitEquipmentQuality567(ctx, characters.EquipmentQualityCommit567{Role: role.ID, Before: target, Box: box, Rule: rule, Seed: seed, Key: key, Hash: hash, Response: reply, Permanent: permanentItems, Now: time.Now()})
		if e != nil {
			return nil, e
		}
		reply = result.Response
		list, e = store.Items(ctx, role.ID)
		if e != nil {
			return nil, e
		}
		target, ok = findSlotItem(list, q.TargetSpace, q.TargetSlot)
		if !ok || target.Template != q.TargetTemplate {
			return nil, fmt.Errorf("quality target refresh failed")
		}
	}
	row := gamewire.StoredItemRecord(target)
	couponRow := gamewire.EmptyItemRecord(q.BoxSlot)
	if it, ok := findSlotItem(list, 0, q.BoxSlot); ok {
		couponRow = gamewire.StoredItemRecord(it)
	}
	out := []entryPacket{}
	if q.TargetSpace == 0 {
		out = append(out, entryPacket{"quality_target_and_material", 0, 14, gamewire.SpaceItemUpdate(0, []gamewire.SpaceRow{{Record: row, LegacyImported: target.LegacyImported}, {Record: couponRow}})})
	} else {
		out = append(out, entryPacket{"quality_target", 0, 14, gamewire.SpaceItemUpdate(q.TargetSpace, []gamewire.SpaceRow{{Record: row, LegacyImported: target.LegacyImported}})}, entryPacket{"quality_material", 0, 14, gamewire.SpaceItemUpdate(0, []gamewire.SpaceRow{{Record: couponRow}})})
	}
	out = append(out, entryPacket{"quality_result", 1, 81, reply})
	return out, nil
}
