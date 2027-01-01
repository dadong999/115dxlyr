package characters

import (
	"context"
	"dnflocal/internal/catalog"
	"fmt"
)

// Move only the exact sourced guild coin from its old material/quick slot
// to the native task bag. The one-million physical stack fallback is not
// the daily guild award ceiling (30k at maximum hall level). Preserve all
// existing valid persisted balances, including those above that ceiling.
func (s *Store) NormalizeGuildCoinTaskPage567(ctx context.Context, tickets *catalog.UpgradeTicketCatalog) (int, error) {
	return s.NormalizeGuildCoinTaskPageWithReport567(ctx, tickets, nil)
}

// A full task page is a per-character capacity issue. Preserve the old stack
// and retry on a later startup after the player makes room.
func (s *Store) NormalizeGuildCoinTaskPageWithReport567(ctx context.Context, tickets *catalog.UpgradeTicketCatalog, deferred func(int64)) (int, error) {
	if !tickets.GuildCoinTaskSource567() {
		return 0, fmt.Errorf("unverified guild coin task source")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	lo, hi, _ := catalog.StackableSlotRange("[quest]")
	rows, e := tx.QueryContext(ctx, "SELECT DISTINCT i.character_id FROM stackable_items i JOIN characters c ON c.id=i.character_id WHERE c.account NOT LIKE 'deleted:%' AND i.template=? AND (i.slot<? OR i.slot>?) ORDER BY i.character_id", catalog.GuildCoinID, lo, hi)
	if e != nil {
		return 0, e
	}
	var roles []int64
	for rows.Next() {
		var role int64
		if e = rows.Scan(&role); e != nil {
			rows.Close()
			return 0, e
		}
		roles = append(roles, role)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return 0, e
	}
	var blocked []int64
	for _, role := range roles {
		used, e := usedBagSlots(ctx, tx, role)
		if e != nil {
			return 0, e
		}
		coin, e := tx.QueryContext(ctx, "SELECT slot,quantity FROM stackable_items WHERE character_id=? AND template=? ORDER BY slot", role, catalog.GuildCoinID)
		if e != nil {
			return 0, e
		}
		var total uint64
		var dest []uint16
		var original []uint16
		for coin.Next() {
			var slot uint16
			var qty uint32
			if e = coin.Scan(&slot, &qty); e != nil {
				coin.Close()
				return 0, e
			}
			if qty == 0 {
				coin.Close()
				return 0, fmt.Errorf("invalid zero guild coin stack")
			}
			total += uint64(qty)
			original = append(original, slot)
			if slot >= lo && slot <= hi {
				dest = append(dest, slot)
			}
		}
		e = coin.Err()
		coin.Close()
		if e != nil {
			return 0, e
		}
		// Existing valid positions retain priority even if a legacy expansion
		// reserved those slots. Then use only actually unlocked free slots.
		need := (total + uint64(catalog.DefaultStackLimit) - 1) / uint64(catalog.DefaultStackLimit)
		for slot := lo; uint64(len(dest)) < need && slot <= hi; slot++ {
			if !used[uint32(slot)] {
				dest = append(dest, slot)
				used[uint32(slot)] = true
			}
		}
		if uint64(len(dest)) < need {
			blocked = append(blocked, role)
			continue
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND template=?", role, catalog.GuildCoinID); e != nil {
			return 0, e
		}
		remaining := total
		for _, slot := range dest {
			if remaining == 0 {
				break
			}
			qty := min(remaining, uint64(catalog.DefaultStackLimit))
			if _, e = tx.ExecContext(ctx, "INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(?,?,?,?)", role, slot, catalog.GuildCoinID, qty); e != nil {
				return 0, e
			}
			remaining -= qty
		}
		if remaining != 0 {
			return 0, fmt.Errorf("guild coin balance did not fit")
		}
		// Historical delivery receipts remain idempotent. For a single merged
		// destination, update old pickup/bag receipts' position only; never
		// touch their awarded quantities or grant a new receipt.
		if need == 1 {
			for _, slot := range original {
				if slot == dest[0] {
					continue
				}
				if e = relocateReceipts(ctx, tx, role, slot, dest[0], catalog.GuildCoinID, 0); e != nil {
					return 0, e
				}
				var exists bool
				if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='bag_rewards')").Scan(&exists); e != nil {
					return 0, e
				}
				if exists {
					if _, e = tx.ExecContext(ctx, "UPDATE bag_rewards SET slot=? WHERE character_id=? AND template=? AND slot=?", dest[0], role, catalog.GuildCoinID, slot); e != nil {
						return 0, e
					}
				}
			}
		}
		var final uint64
		if e = tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(quantity),0) FROM stackable_items WHERE character_id=? AND template=?", role, catalog.GuildCoinID).Scan(&final); e != nil || final != total {
			return 0, fmt.Errorf("guild coin balance changed: %w", e)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if deferred != nil {
		for _, role := range blocked {
			deferred(role)
		}
	}
	return len(roles) - len(blocked), nil
}
