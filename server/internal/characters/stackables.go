package characters

import (
	"context"
	"database/sql"
	"fmt"

	"dnflocal/internal/catalog"
)

func (s *Store) CollectStackable(ctx context.Context, role int64, origin string, template, limit uint32, ranges ...[2]uint16) (Item, error) {
	rows, err := s.CollectStackableCount(ctx, role, origin, template, 1, limit, ranges...)
	if err != nil {
		return Item{}, err
	}
	return rows[0], nil
}

// CollectStackableCount commits a whole scene stack and its pickup receipt
// together. A replay resolves the original destination, never another grant.
func (s *Store) CollectStackableCount(ctx context.Context, role int64, origin string, template, count, limit uint32, ranges ...[2]uint16) ([]Item, error) {
	if role <= 0 || origin == "" || template == 0 || count == 0 {
		return nil, fmt.Errorf("invalid stackable pickup")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if rows, shared, e := sharedMaterialPickup(ctx, tx, role, origin, template, count); shared || e != nil {
		if e != nil {
			return nil, e
		}
		return rows, tx.Commit()
	}
	var first Item
	err = tx.QueryRowContext(ctx, "SELECT slot,template FROM stackable_pickups WHERE origin=? AND character_id=?", origin, role).Scan(&first.Slot, &first.Template)
	if err == nil {
		if first.Template != template {
			return nil, fmt.Errorf("pickup receipt conflict")
		}
		if item, shared, e := sharedBalanceCN(ctx, tx, role, template); shared || e != nil {
			if e != nil {
				return nil, e
			}
			return []Item{item}, nil
		}
		err = tx.QueryRowContext(ctx, "SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=?", role, first.Slot, template).Scan(&first.Quantity)
		if err != nil {
			return nil, err
		}
		return []Item{first}, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	var items []Item
	if template == 1 {
		coin, err := reviveCoinsTx(ctx, tx, role, count)
		if err != nil {
			return nil, err
		}
		items = []Item{coin}
	} else {
		bounds := [2]uint16{65, 120}
		if len(ranges) != 0 {
			bounds = ranges[0]
		}
		items, err = stackPickup(ctx, tx, role, template, count, catalog.EffectiveStackLimit(limit), bounds)
		if err != nil {
			return nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO stackable_pickups VALUES(?,?,?,?)", origin, role, items[0].Slot, template); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return items, nil
}

// Fill existing stacks (including a matching quickbar item) before using
// vacancies on this item's page. Plan the whole drop in a single bag read.
func stackPickup(ctx context.Context, tx *sql.Tx, role int64, template, count, limit uint32, bounds [2]uint16) ([]Item, error) {
	if item, shared, err := creditSharedCN(ctx, tx, role, template, count); err != nil {
		return nil, err
	} else if shared {
		return []Item{item}, nil
	}
	lo, hi := bounds[0], bounds[1]
	if template == catalog.GuildCoinID {
		lo, hi, _ = catalog.StackableSlotRange("[quest]")
	}
	if lo < 9 || hi < lo || hi > 360 {
		return nil, fmt.Errorf("invalid source item bag range")
	}
	level, err := inventoryTier(ctx, tx, role)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT slot,template,quantity FROM stackable_items WHERE character_id=? AND (slot BETWEEN 3 AND 8 OR slot BETWEEN ? AND ?)
		UNION ALL SELECT slot,0,0 FROM items WHERE character_id=? AND space=0 AND slot BETWEEN ? AND ? ORDER BY slot`,
		role, lo, hi, role, lo, hi)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var used [361]bool
	var updates []Item
	add := func(slot uint16, current uint32) {
		n := min(count, limit-current)
		updates = append(updates, Item{Slot: slot, Template: template, Quantity: current + n})
		count -= n
	}
	for rows.Next() {
		var slot uint16
		var id, quantity uint32
		if err = rows.Scan(&slot, &id, &quantity); err != nil {
			return nil, err
		}
		if used[slot] {
			return nil, fmt.Errorf("overlapping inventory at slot %d", slot)
		}
		used[slot] = true
		if count > 0 && id == template && quantity < limit {
			add(slot, quantity)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for slot := lo; count > 0 && slot <= hi; slot++ {
		if !used[slot] && !inventorySlotLocked(slot, level) {
			add(slot, 0)
		}
	}
	if count > 0 {
		return nil, fmt.Errorf("stackable bag full")
	}
	for _, item := range updates {
		if _, err = tx.ExecContext(ctx, `INSERT INTO stackable_items VALUES(?,?,?,?)
			ON CONFLICT(character_id,slot) DO UPDATE SET quantity=excluded.quantity`, role, item.Slot, template, item.Quantity); err != nil {
			return nil, err
		}
	}
	return updates, nil
}
