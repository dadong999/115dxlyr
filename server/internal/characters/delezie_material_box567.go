package characters

import (
	"bytes"
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"encoding/json"
	"fmt"
)

// A specific already-purchased fixed gift. Receipts and item mutations share
// the same transaction; a repeated captured request cannot consume twice.
func (s *Store) OpenDelezieMaterialBox567(ctx context.Context, role int64, tickets *catalog.UpgradeTicketCatalog, slot uint16, count uint32, key string, permits ...BoosterBatch567) (Item, []BoosterGranted, error) {
	var out EventBoxResult567
	lo, hi, _ := StackableSlotRange("[booster]")
	if role <= 0 || key == "" || slot < lo || slot > hi || !batchAllowed567(catalog.DelezieMaterialBox567, count, permits) {
		return out.Used, nil, fmt.Errorf("invalid Delezie box request")
	}
	child, reward, err := tickets.DelezieMaterialBoxRule567()
	if err != nil {
		return out.Used, nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out.Used, nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS event_box_receipt567(role INTEGER NOT NULL,request_key TEXT NOT NULL,payload BLOB NOT NULL,result BLOB NOT NULL,PRIMARY KEY(role,request_key))"); err != nil {
		return out.Used, nil, err
	}
	key = "delezie-material:" + key
	payload, _ := json.Marshal([]uint32{uint32(slot), catalog.DelezieMaterialBox567, count})
	var prev, data []byte
	err = tx.QueryRowContext(ctx, "SELECT payload,result FROM event_box_receipt567 WHERE role=? AND request_key=?", role, key).Scan(&prev, &data)
	if err == nil {
		if !bytes.Equal(prev, payload) {
			return out.Used, nil, fmt.Errorf("Delezie box request conflict")
		}
		if err = json.Unmarshal(data, &out); err != nil {
			return out.Used, nil, err
		}
		return out.Used, out.Granted, tx.Commit()
	} else if err != sql.ErrNoRows {
		return out.Used, nil, err
	}
	var level uint32
	if err = tx.QueryRowContext(ctx, "SELECT level FROM characters WHERE id=? AND account<>'' AND account NOT LIKE 'deleted:%'", role).Scan(&level); err != nil || level < 1 {
		return out.Used, nil, fmt.Errorf("invalid Delezie box role")
	}
	out.Used = Item{Slot: slot, Template: catalog.DelezieMaterialBox567}
	if err = tx.QueryRowContext(ctx, "SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=?", role, slot, out.Used.Template).Scan(&out.Used.Quantity); err != nil || out.Used.Quantity < count {
		return out.Used, nil, fmt.Errorf("missing Delezie box stack")
	}
	out.Used.Quantity -= count
	if out.Used.Quantity == 0 {
		_, err = tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=?", role, slot, out.Used.Template)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE stackable_items SET quantity=? WHERE character_id=? AND slot=? AND template=?", out.Used.Quantity, role, slot, out.Used.Template)
	}
	if err != nil {
		return out.Used, nil, err
	}
	used, err := usedBagSlots(ctx, tx, role)
	if err != nil {
		return out.Used, nil, err
	}
	first, last, ok := StackableSlotRange(child.Kind)
	if !ok {
		return out.Used, nil, fmt.Errorf("missing Delezie reward page")
	}
	// Individual draws keep the standard S160 reveal rows and correctly
	// handle stack-limit placement. Each verified source draw yields 16.
	total := uint64(count) * uint64(reward.Count)
	if total > uint64(^uint32(0)) {
		return out.Used, nil, fmt.Errorf("Delezie reward overflow")
	}
	if len(permits) == 0 {
		// Preserve legacy direct API result shape: one 16-unit row per box.
		for n := uint32(0); n < count; n++ {
			row, e := placeStackable(ctx, tx, role, reward.Template, reward.Count, child.StackLimit, first, last, used)
			if e != nil {
				return out.Used, nil, e
			}
			out.Granted = append(out.Granted, BoosterGranted{Template: reward.Template, Count: reward.Count, Slot: row.Slot})
		}
	} else {
		out.Granted, err = placeBoosterStacks567(ctx, tx, role, reward.Template, uint32(total), child.StackLimit, first, last, used)
		if err != nil {
			return out.Used, nil, err
		}
	}
	if len(permits) == 1 {
		if err = saveBoosterBatch567(ctx, tx, role, permits[0], out.Used, out.Granted); err != nil {
			return out.Used, nil, err
		}
	}
	data, err = json.Marshal(out)
	if err != nil {
		return out.Used, nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO event_box_receipt567 VALUES(?,?,?,?)", role, key, payload, data); err != nil {
		return out.Used, nil, err
	}
	return out.Used, out.Granted, tx.Commit()
}
