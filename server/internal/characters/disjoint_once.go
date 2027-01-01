package characters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
)

var ErrDisjointBagFull = errors.New("disjoint reward page is full")

// DisjointGrant is a server-resolved stackable reward, before bag placement.
type DisjointGrant struct {
	Template, Count, StackLimit uint32
	Kind                        string
}

// Count is the delta sent by C26. Item.Quantity is the new stack total.
type DisjointResult struct {
	Item  Item
	Count uint32
}

// LookupDisjoint must precede reading the source slots. They may have been
// emptied or reused after the original request succeeded.
func (s *Store) LookupDisjoint(ctx context.Context, role int64, operationKey string, request []byte) ([]DisjointResult, bool, error) {
	if role <= 0 || operationKey == "" || len(request) == 0 {
		return nil, false, fmt.Errorf("invalid disjoint identity")
	}
	return lookupDisjoint(ctx, s.db, role, "disjoint:"+operationKey, sha256.Sum256(request))
}

func lookupDisjoint(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, role int64, key string, hash [32]byte) ([]DisjointResult, bool, error) {
	var saved, raw []byte
	err := q.QueryRowContext(ctx, "SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?", role, key).Scan(&saved, &raw)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !bytes.Equal(saved, hash[:]) {
		return nil, false, fmt.Errorf("conflicting disjoint replay")
	}
	var rows []DisjointResult
	if err = json.Unmarshal(raw, &rows); err != nil {
		return nil, false, err
	}
	return rows, true, nil
}

// DisjointEquipmentOnce reserves the request under the SQLite write lock.
// Any error rolls back both the receipt and all bag and armory changes.
func (s *Store) DisjointEquipmentOnce(ctx context.Context, role int64, operationKey string, request []byte, sources []Item, rewards []DisjointGrant, credits []ArmoryCredit, expert ...ExpertDisjointCommit567) ([]DisjointResult, bool, error) {
	if role <= 0 || operationKey == "" || len(request) == 0 {
		return nil, false, fmt.Errorf("invalid disjoint identity")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	key := "disjoint:" + operationKey
	hash := sha256.Sum256(request)
	res, err := tx.ExecContext(ctx, `INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at)
  VALUES(?,?,?,x'',?) ON CONFLICT(character_id,operation_key) DO NOTHING`, role, key, hash[:], time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, false, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, false, err
	} else if n == 0 {
		return lookupDisjoint(ctx, tx, role, key, hash)
	}
	if len(sources) == 0 || len(sources) > 56 || len(rewards) == 0 && len(credits) == 0 {
		return nil, false, fmt.Errorf("invalid disjoint exchange")
	}
	available := make(map[uint32]uint32)
	for _, src := range sources {
		if err := removeDisjointSource(ctx, tx, role, src); err != nil {
			return nil, false, err
		}
		available[src.Template]++
	}
	// A batch can include two distinct items of the same template. The
	// journal applies its limit once per template, after grouping the batch.
	var grouped []ArmoryCredit
	creditIndex := make(map[uint32]int)
	for _, credit := range credits {
		if credit.Count == 0 || credit.Count > available[credit.Template] {
			return nil, false, fmt.Errorf("disjoint armory credit exceeds sources")
		}
		available[credit.Template] -= credit.Count
		if index, exists := creditIndex[credit.Template]; exists {
			if grouped[index].Maximum != credit.Maximum {
				return nil, false, fmt.Errorf("inconsistent armory limit for %d", credit.Template)
			}
			grouped[index].Count += credit.Count
		} else {
			creditIndex[credit.Template] = len(grouped)
			grouped = append(grouped, credit)
		}
	}
	rows, err := placeDisjointRewards(ctx, tx, role, rewards)
	if err != nil {
		return nil, false, err
	}
	if err := addArmoryTx(ctx, tx, role, grouped); err != nil {
		return nil, false, err
	}
	if len(expert) > 1 {
		return nil, false, fmt.Errorf("invalid expert disjoint changes")
	}
	if len(expert) == 1 {
		if err := applyExpertDisjoint567(ctx, tx, role, expert[0]); err != nil {
			return nil, false, err
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return nil, false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE item_use_replay SET response=? WHERE character_id=? AND operation_key=?", raw, role, key); err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return rows, false, nil
}

func removeDisjointSource(ctx context.Context, tx *sql.Tx, role int64, src Item) error {
	if src.ID <= 0 || src.Template == 0 || src.Space != 0 || src.Slot < 9 || src.Slot > 64 {
		return fmt.Errorf("invalid disjoint source")
	}
	// Missing item_growth represents unmodified equipment. Preserve the CN
	// protection flags, including sort lock, for equipment with stored state.
	if b := src.State; len(b) > 0 && (len(b) != 212 || b[109] != 0 || b[96] != 0 || b[13] != 0 || b[10]&0xe0 != 0) {
		return fmt.Errorf("protected disjoint source at slot %d", src.Slot)
	}
	var actual []byte
	err := tx.QueryRowContext(ctx, `SELECT g.state FROM items i LEFT JOIN item_growth g ON g.item_id=i.id
  WHERE i.id=? AND i.character_id=? AND i.space=0 AND i.slot=? AND i.template=? AND i.durability=?
  AND (g.character_id IS NULL OR g.character_id=i.character_id)`, src.ID, role, src.Slot, src.Template, src.Durability).Scan(&actual)
	if err == sql.ErrNoRows || err == nil && !bytes.Equal(actual, src.State) {
		return fmt.Errorf("stale disjoint source at slot %d", src.Slot)
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM item_random_options WHERE item_id=?", src.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM item_growth WHERE item_id=? AND character_id=?", src.ID, role); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM items WHERE id=? AND character_id=? AND space=0 AND slot=?", src.ID, role, src.Slot)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return fmt.Errorf("disjoint source not removed")
	}
	return nil
}

// Fill matching stacks on the target page first. A material cannot be
// merged into a same-template quickbar or off-page stack. Repeated grants
// accumulate into one response delta for each occupied destination slot.
func placeDisjointRewards(ctx context.Context, tx *sql.Tx, role int64, grants []DisjointGrant) ([]DisjointResult, error) {
	level, err := inventoryTier(ctx, tx, role)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT slot,template,quantity FROM stackable_items WHERE character_id=? AND slot BETWEEN 65 AND 360
  UNION ALL SELECT slot,0,0 FROM items WHERE character_id=? AND space=0 AND slot BETWEEN 65 AND 360`, role, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type stack struct{ template, quantity uint32 }
	page := make(map[uint16]stack)
	for rows.Next() {
		var slot uint16
		var v stack
		if err := rows.Scan(&slot, &v.template, &v.quantity); err != nil {
			return nil, err
		}
		if _, ok := page[slot]; ok {
			return nil, fmt.Errorf("overlapping inventory at slot %d", slot)
		}
		page[slot] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	bySlot := make(map[uint16]int)
	var out []DisjointResult
	for _, g := range grants {
		lo, hi, ok := StackableSlotRange(g.Kind)
		if !ok || g.Kind == "" || g.Template <= 2 || g.Count == 0 {
			return nil, fmt.Errorf("invalid disjoint grant")
		}
		if IsStarShard567(g.Template) {
			if err := creditStarShard567(ctx, tx, role, g.Template, g.Count); err != nil {
				return nil, err
			}
			continue // N2836 publishes the balance, not an item slot.
		}
		if item, shared, err := creditSharedCN(ctx, tx, role, g.Template, g.Count); err != nil {
			return nil, err
		} else if shared {
			index, exists := bySlot[item.Slot]
			if !exists {
				if len(out) == 255 {
					return nil, fmt.Errorf("too many disjoint reward slots")
				}
				index = len(out)
				bySlot[item.Slot] = index
				out = append(out, DisjointResult{})
			}
			out[index].Item = item
			out[index].Count += g.Count
			continue
		}
		limit := catalog.EffectiveStackLimit(g.StackLimit)
		left := g.Count
		for _, merge := range []bool{true, false} {
			for slot := lo; slot <= hi && left > 0; slot++ {
				if inventorySlotLocked(slot, level) {
					continue
				}
				current, used := page[slot]
				if merge != used || used && (current.template != g.Template || current.quantity >= limit) {
					continue
				}
				n := min(left, limit-current.quantity)
				current.template = g.Template
				current.quantity += n
				left -= n
				page[slot] = current
				index, exists := bySlot[slot]
				if !exists {
					if len(out) == 255 {
						return nil, fmt.Errorf("too many disjoint reward slots")
					}
					index = len(out)
					bySlot[slot] = index
					out = append(out, DisjointResult{Item: Item{Slot: slot, Template: g.Template}})
				}
				out[index].Item.Quantity = current.quantity
				out[index].Count += n
			}
		}
		if left > 0 {
			return nil, fmt.Errorf("%w (%d-%d)", ErrDisjointBagFull, lo, hi)
		}
	}
	for _, r := range out {
		if IsSharedSlotCN(r.Item.Slot) {
			continue
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(?,?,?,?)
   ON CONFLICT(character_id,slot) DO UPDATE SET quantity=excluded.quantity`, role, r.Item.Slot, r.Item.Template, r.Item.Quantity); err != nil {
			return nil, err
		}
	}
	return out, nil
}
