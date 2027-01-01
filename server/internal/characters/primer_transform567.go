package characters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
)

type PrimerMove567 struct {
	Source      Item
	Destination Item
}
type PrimerCreate567 struct {
	Item  Item
	Stock bool
}
type PrimerReturn567 struct {
	Source      Item
	Maximum     uint32
	VirtualMist bool
}
type PrimerPlan567 struct {
	Moves          []PrimerMove567
	Returns        []PrimerReturn567
	Creates        []PrimerCreate567
	Costs, Refunds map[uint32]uint32
}

// Whole-page exchange: persisted role, current account season, exact inventory
// addresses, journal and vat balances, refund and receipt all share a transaction.
func (s *Store) ChangePrimer567(ctx context.Context, role int64, key string, req, response []byte, initial []ArmoryCredit, season catalog.OathSeason567, useVault bool, plan func([]Item, map[uint32]uint32, map[uint32]bool, byte, uint32) (PrimerPlan567, error)) error {
	if role <= 0 || key == "" || len(req) != 192 && len(req) != 191 || len(response) != 8 || response[0] != 1 || plan == nil {
		return fmt.Errorf("invalid primer exchange")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	hash := sha256.Sum256(req)
	var old, reply []byte
	e = tx.QueryRowContext(ctx, "SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?", role, key).Scan(&old, &reply)
	if e == nil {
		if !bytes.Equal(old, hash[:]) || !bytes.Equal(reply, response) {
			return fmt.Errorf("primer replay mismatch")
		}
		return tx.Commit()
	}
	if e != sql.ErrNoRows {
		return e
	}
	var level byte
	// The current CN567 season ledger is bound to local-stage1, not a caller
	// supplied account or arbitrary character. All its live roles share XP.
	if e = tx.QueryRowContext(ctx, "SELECT level FROM characters WHERE id=? AND account='local-stage1'", role).Scan(&level); e != nil || level < 115 {
		return fmt.Errorf("primer requires owned lv115 character")
	}
	if e = ensureOathXP567(ctx, tx); e != nil {
		return e
	}
	progress, e := oathProgress567(ctx, tx, romeo567Week(time.Now()))
	if e != nil {
		return e
	}
	mistLevel := season.Level(level, progress.XP)
	if _, e = initArmoryTx(ctx, tx, role, initial); e != nil {
		return e
	}
	stockRows, e := armoryStockTx(ctx, tx, role)
	if e != nil {
		return e
	}
	stock := map[uint32]uint32{}
	for _, r := range stockRows {
		stock[r.Template] = r.Count
	}
	items, e := armoryEquipment(ctx, tx, role)
	if e != nil {
		return e
	}
	used, e := usedBagSlots(ctx, tx, role)
	if e != nil {
		return e
	}
	change, e := plan(items, stock, used, level, mistLevel)
	if e != nil {
		return e
	}
	if len(change.Moves) > 24 || len(change.Creates) > 12 || len(change.Returns) > 12 {
		return fmt.Errorf("invalid primer change count")
	}
	if e = spendUpgradeCosts567(ctx, tx, role, change.Costs, useVault); e != nil {
		return e
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	seen := map[int64]bool{}
	for _, ret := range change.Returns {
		it := ret.Source
		if it.ID <= 0 || seen[it.ID] || it.Space != 3 || it.Slot < 38 || it.Slot > 49 || (!ret.VirtualMist && ret.Maximum == 0) || (ret.VirtualMist && (it.Slot != 49 || ret.Maximum != 0)) || !PrimerJournalSafe567(it) {
			return fmt.Errorf("unsafe primer journal return")
		}
		// A physical stone with auxiliary random options cannot be represented by
		// a count-only equipment journal. Reject instead of losing that state.
		var options bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM item_random_options WHERE item_id=?)", it.ID).Scan(&options); e != nil {
			return e
		}
		if options {
			return fmt.Errorf("primer has unsupported attached options")
		}
		if !ret.VirtualMist {
			var count uint32
			e = tx.QueryRowContext(ctx, "SELECT quantity FROM character_armory_item WHERE character_id=? AND item_id=?", role, it.Template).Scan(&count)
			if e != nil && e != sql.ErrNoRows {
				return e
			}
			// Native oath journal entries are unique registrations (max 1). A
			// displaced duplicate oath therefore leaves that registration available
			// rather than inventing a second stock or returning a duplicate object.
			if count > ret.Maximum || count == ret.Maximum && (it.Slot != 49 || ret.Maximum != 1) {
				return fmt.Errorf("primer journal count full")
			}
			if count < ret.Maximum {
				if e = applyArmoryCredits(ctx, tx, role, []ArmoryCredit{{Template: it.Template, Count: 1, Maximum: ret.Maximum}}); e != nil {
					return e
				}
			}
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM item_growth WHERE item_id=? AND character_id=?", it.ID, role); e != nil {
			return e
		}
		if e = armoryUpdate(ctx, tx, "DELETE FROM items WHERE id=? AND character_id=? AND space=? AND slot=? AND template=?", it.ID, role, it.Space, it.Slot, it.Template); e != nil {
			return e
		}
		seen[it.ID] = true
	}

	for _, m := range change.Moves {
		it, d := m.Source, m.Destination
		if it.ID <= 0 || seen[it.ID] || d.ID != it.ID || it.Template != d.Template || len(d.State) != 212 || binary.LittleEndian.Uint32(d.State[2:]) != d.Template || binary.LittleEndian.Uint16(d.State) != d.Slot {
			return fmt.Errorf("invalid primer move")
		}
		seen[it.ID] = true
		// Temporary slots never become visible outside this atomic transaction.
		if e = armoryUpdate(ctx, tx, "UPDATE items SET slot=-id WHERE id=? AND character_id=? AND space=? AND slot=? AND template=?", it.ID, role, it.Space, it.Slot, it.Template); e != nil {
			return e
		}
	}
	for _, m := range change.Moves {
		d := m.Destination
		if e = armoryUpdate(ctx, tx, "UPDATE items SET space=?,slot=? WHERE id=? AND character_id=? AND slot=-id", d.Space, d.Slot, d.ID, role); e != nil {
			return e
		}
		if e = armoryUpdate(ctx, tx, "INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?) ON CONFLICT(item_id) DO UPDATE SET state=excluded.state,updated_at=excluded.updated_at WHERE item_growth.character_id=excluded.character_id", d.ID, role, d.State, now); e != nil {
			return e
		}
	}
	for i, c := range change.Creates {
		it := c.Item
		if it.Space != 3 || !catalog.IsOathSlot(it.Slot) || it.Template == 0 || len(it.State) != 212 || binary.LittleEndian.Uint32(it.State[2:]) != it.Template || binary.LittleEndian.Uint16(it.State) != it.Slot {
			return fmt.Errorf("invalid primer creation")
		}
		if c.Stock {
			if e = armoryUpdate(ctx, tx, "UPDATE character_armory_item SET quantity=quantity-1 WHERE character_id=? AND item_id=? AND quantity>0", role, it.Template); e != nil {
				return e
			}
		}
		r, e := tx.ExecContext(ctx, "INSERT INTO items(character_id,space,slot,template,durability,origin) VALUES(?,?,?,?,?,?)", role, it.Space, it.Slot, it.Template, it.Durability, fmt.Sprintf("primer-transform:%d:%s:%d", role, key, i))
		if e != nil {
			return e
		}
		id, e := r.LastInsertId()
		if e != nil {
			return e
		}
		if e = armoryUpdate(ctx, tx, "INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?)", id, role, it.State, now); e != nil {
			return e
		}
	}
	for id, n := range change.Refunds {
		if n == 0 {
			return fmt.Errorf("invalid primer refund")
		}
		if _, active, e := sharedMaterialDelta(ctx, tx, role, id, int64(n)); e != nil {
			return e
		} else if active {
			continue
		}
		if _, active, e := eventCurrencyDelta567(ctx, tx, role, id, int64(n)); e != nil {
			return e
		} else if active {
			continue
		}
		used, e := usedBagSlots(ctx, tx, role)
		if e != nil {
			return e
		}
		if _, e = placeStackable(ctx, tx, role, id, n, catalog.EffectiveStackLimit(0), 100, 184, used); e != nil {
			return fmt.Errorf("primer refund storage: %w", e)
		}
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at) VALUES(?,?,?,?,?)", role, key, hash[:], response, now); e != nil {
		return e
	}
	return tx.Commit()
}

// A primer journal count cannot retain private per-instance modification.
// Native tuning is handled separately by transfer/refund. Header identity,
// server quantity metadata, durability and official armory/journal flags
// are the only permissible remaining nonzero fields.
func PrimerJournalSafe567(it Item) bool {
	if len(it.State) == 0 {
		return true
	}
	if len(it.State) != 212 || binary.LittleEndian.Uint32(it.State[2:]) != it.Template || it.State[197] > 3 {
		return false
	}
	for i, v := range it.State {
		if i < 10 || i == 11 || i == 12 || i == 197 {
			continue
		}
		if i == 123 && v&^byte(0x90) == 0 {
			continue
		}
		if v != 0 {
			return false
		}
	}
	return true
}
