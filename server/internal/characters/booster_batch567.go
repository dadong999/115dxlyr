package characters

import (
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"encoding/binary"
	"encoding/json"
	"fmt"
)

type BoosterBatch567 struct {
	Template, Total, Limit uint32
	Key                    string
}

func (b BoosterBatch567) ValidFor(template, count uint32) bool {
	return b.Template == template && template != 0 && b.Total == count && count > 0 && count <= 10000 && b.Limit > 0 && b.Limit <= 1500 && b.Key != "" && (b.Limit != 1 || count == 1)
}
func (b BoosterBatch567) Chunks() []uint32 {
	if !b.ValidFor(b.Template, b.Total) {
		return nil
	}
	var out []uint32
	for n := b.Total; n > 0; {
		k := min(n, b.Limit)
		out = append(out, k)
		n -= k
	}
	return out
}
func batchAllowed567(template, count uint32, p []BoosterBatch567) bool {
	if len(p) == 0 {
		return count > 0 && count <= 100
	}
	return len(p) == 1 && p[0].ValidFor(template, count)
}
func boosterTable567(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}) error {
	_, e := q.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS booster_batch_receipt567(role INTEGER NOT NULL,request_key TEXT NOT NULL,slot INTEGER NOT NULL,template INTEGER NOT NULL,count INTEGER NOT NULL,result BLOB NOT NULL,PRIMARY KEY(role,request_key))")
	return e
}
func boosterReplayTx567(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, role int64, key string, slot uint16, count uint32) (Item, []BoosterGranted, bool, error) {
	var out EventBoxResult567
	var oldSlot uint16
	var oldCount uint32
	var raw []byte
	e := q.QueryRowContext(ctx, "SELECT slot,count,result FROM booster_batch_receipt567 WHERE role=? AND request_key=?", role, key).Scan(&oldSlot, &oldCount, &raw)
	if e == sql.ErrNoRows {
		return out.Used, nil, false, nil
	}
	if e != nil {
		return out.Used, nil, false, e
	}
	if oldSlot != slot || oldCount != count {
		return out.Used, nil, false, fmt.Errorf("booster replay conflict")
	}
	e = json.Unmarshal(raw, &out)
	return out.Used, out.Granted, e == nil, e
}
func (s *Store) BoosterReplay567(ctx context.Context, role int64, key string, slot uint16, count uint32) (Item, []BoosterGranted, bool, error) {
	if e := boosterTable567(ctx, s.db); e != nil {
		return Item{}, nil, false, e
	}
	return boosterReplayTx567(ctx, s.db, role, key, slot, count)
}
func saveBoosterBatch567(ctx context.Context, tx *sql.Tx, role int64, permit BoosterBatch567, used Item, granted []BoosterGranted) error {
	if !permit.ValidFor(used.Template, permit.Total) {
		return fmt.Errorf("invalid booster permit")
	}
	totals := map[uint32]uint64{}
	for _, g := range granted {
		totals[g.Template] += uint64(g.Count)
		if g.Template == 0 || g.Count == 0 || totals[g.Template] > uint64(^uint32(0)) || len(totals) > 4000 {
			return fmt.Errorf("booster display overflow")
		}
	}
	if e := boosterTable567(ctx, tx); e != nil {
		return e
	}
	raw, e := json.Marshal(EventBoxResult567{Used: used, Granted: granted})
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO booster_batch_receipt567 VALUES(?,?,?,?,?,?)", role, permit.Key, used.Slot, used.Template, permit.Total, raw)
	return e
}

func placeBoosterStacks567(ctx context.Context, tx *sql.Tx, role int64, id, n, cap uint32, lo, hi uint16, used map[uint32]bool) ([]BoosterGranted, error) {
	if row, ok, e := eventCurrencyDelta567(ctx, tx, role, id, int64(n)); ok || e != nil {
		return []BoosterGranted{{Template: id, Count: n, Slot: row.Slot}}, e
	}
	if row, ok, e := creditSharedCN(ctx, tx, role, id, n); ok || e != nil {
		return []BoosterGranted{{Template: id, Count: n, Slot: row.Slot}}, e
	}
	// Preserve the original native task-page override even if a legacy
	// item index supplied the old material-page classification.
	if id == catalog.GuildCoinID {
		lo, hi, _ = catalog.StackableSlotRange("[quest]")
	}
	cap = catalog.EffectiveStackLimit(cap)
	var out []BoosterGranted
	hasStates, e := skinTable567(ctx, tx, "account_vault_stack_state")
	if e != nil {
		return nil, e
	}
	query := "SELECT i.slot,i.quantity,NULL FROM stackable_items i"
	if hasStates {
		query = "SELECT i.slot,i.quantity,a.state FROM stackable_items i LEFT JOIN account_vault_stack_state a ON a.character_id=i.character_id AND a.space=0 AND a.slot=i.slot"
	}
	rows, e := tx.QueryContext(ctx, query+" WHERE i.character_id=? AND i.template=? AND i.slot BETWEEN ? AND ? AND i.quantity<? ORDER BY i.slot", role, id, lo, hi, cap)
	if e != nil {
		return nil, e
	}
	type stack struct {
		slot     uint16
		quantity uint32
		state    []byte
	}
	var avail []stack
	for rows.Next() {
		var x stack
		if e = rows.Scan(&x.slot, &x.quantity, &x.state); e != nil {
			rows.Close()
			return nil, e
		}
		// Generic booster rewards have no instance metadata. Only combine
		// them with a plain, permanent stack, never a timed vault withdrawal.
		if x.state != nil && !plainBoosterStack567(x.state, x.slot, id, x.quantity) {
			continue
		}
		avail = append(avail, x)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	for _, x := range avail {
		if n == 0 {
			break
		}
		v := min(n, cap-x.quantity)
		if e = armoryUpdate(ctx, tx, "UPDATE stackable_items SET quantity=quantity+? WHERE character_id=? AND slot=? AND template=? AND quantity=?", v, role, x.slot, id, x.quantity); e != nil {
			return nil, e
		}
		if x.state != nil {
			next := append([]byte(nil), x.state...)
			binary.LittleEndian.PutUint32(next[6:10], x.quantity+v)
			if e = armoryUpdate(ctx, tx, "UPDATE account_vault_stack_state SET state=? WHERE character_id=? AND space=0 AND slot=? AND template=? AND state=?", next, role, x.slot, id, x.state); e != nil {
				return nil, e
			}
		}
		n -= v
		out = append(out, BoosterGranted{Template: id, Count: v, Slot: x.slot})
	}
	for slot := uint32(lo); slot <= uint32(hi) && n > 0; slot++ {
		if used[slot] {
			continue
		}
		v := min(n, cap)
		if _, e = tx.ExecContext(ctx, "INSERT INTO stackable_items VALUES(?,?,?,?)", role, slot, id, v); e != nil {
			return nil, e
		}
		used[slot] = true
		n -= v
		out = append(out, BoosterGranted{Template: id, Count: v, Slot: uint16(slot)})
	}
	if n != 0 {
		return nil, fmt.Errorf("booster reward bag full")
	}
	return out, nil
}

func plainBoosterStack567(state []byte, slot uint16, id, count uint32) bool {
	le := binary.LittleEndian
	if len(state) != 212 || le.Uint16(state) != slot || le.Uint32(state[2:]) != id || le.Uint32(state[6:]) != count {
		return false
	}
	if deadline := le.Uint32(state[56:]); deadline != 0 && deadline != ^uint32(0) {
		return false
	}
	for i := 10; i < len(state); i++ {
		if (i < 56 || i >= 60) && state[i] != 0 {
			return false
		}
	}
	return true
}
