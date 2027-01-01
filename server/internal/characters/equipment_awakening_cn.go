package characters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"fmt"
	"sort"
	"time"

	"dnflocal/internal/catalog"
)

// 56.7.15 装备调适/升品持久化。对照 C# Cn115EquipmentAwakening.Awaken 与
// Cn110EquipmentBulk.ResetAwakening:同一事务里完成幂等回放、装备状态重写、
// 金币/账号共享材料/背包材料扣除，失败整体回滚。

func awakeningReplay(ctx context.Context, tx *sql.Tx, role int64, key string, identityHash []byte) (bool, []byte, error) {
	var storedHash, storedResponse []byte
	err := tx.QueryRowContext(ctx, `SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?`, role, key).Scan(&storedHash, &storedResponse)
	if err == sql.ErrNoRows {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	if !bytes.Equal(storedHash, identityHash) {
		return false, nil, fmt.Errorf("awakening operation key belongs to a different request")
	}
	return true, append([]byte(nil), storedResponse...), nil
}

type awakeningItemRow struct {
	id, template uint32
	durability   uint16
	state        []byte
}

func loadAwakeningItem(ctx context.Context, tx *sql.Tx, role int64, space byte, slot int16) (awakeningItemRow, error) {
	var row awakeningItemRow
	var state []byte
	err := tx.QueryRowContext(ctx, `SELECT i.id,i.template,i.durability,g.state FROM items i
		LEFT JOIN item_growth g ON g.item_id=i.id AND g.character_id=i.character_id
		WHERE i.character_id=? AND i.space=? AND i.slot=?`, role, int(space), int(slot)).Scan(&row.id, &row.template, &row.durability, &state)
	if err == sql.ErrNoRows {
		return row, fmt.Errorf("missing awakening equipment")
	}
	if err != nil {
		return row, err
	}
	if len(state) == 212 {
		row.state = append([]byte(nil), state...)
		return row, nil
	}
	if len(state) != 0 {
		return row, fmt.Errorf("invalid awakening state length %d", len(state))
	}
	// Fresh numeric equipment has no item_growth row yet; build the same
	// zero state the wire encoder starts from.
	st := make([]byte, 212)
	binary.LittleEndian.PutUint16(st[0:2], uint16(slot))
	binary.LittleEndian.PutUint32(st[2:6], row.template)
	binary.LittleEndian.PutUint16(st[11:13], row.durability)
	row.state = st
	return row, nil
}

func checkAwakeningState(row awakeningItemRow, space byte, slot int16) error {
	if space != 0 && space != 3 || space == 0 && slot < 9 {
		return fmt.Errorf("invalid equipment awakening address")
	}
	if binary.LittleEndian.Uint32(row.state[2:6]) != row.template {
		return fmt.Errorf("invalid awakening equipment state")
	}
	if row.state[13] != 0 || row.state[109] != 0 {
		return fmt.Errorf("locked, sealed or expired awakening equipment")
	}
	return nil
}

func debitBagTemplate(ctx context.Context, tx *sql.Tx, role int64, template, count uint32) error {
	if count == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT slot,quantity FROM stackable_items WHERE character_id=? AND template=? ORDER BY slot`, role, template)
	if err != nil {
		return err
	}
	type stack struct {
		slot     int
		quantity uint32
	}
	var stacks []stack
	for rows.Next() {
		var s stack
		if err := rows.Scan(&s.slot, &s.quantity); err != nil {
			rows.Close()
			return err
		}
		stacks = append(stacks, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	remaining := count
	for _, s := range stacks {
		if remaining == 0 {
			break
		}
		take := s.quantity
		if take > remaining {
			take = remaining
		}
		left := s.quantity - take
		if left == 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM stackable_items WHERE character_id=? AND slot=?`, role, s.slot); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE stackable_items SET quantity=? WHERE character_id=? AND slot=?`, left, role, s.slot); err != nil {
			return err
		}
		remaining -= take
	}
	if remaining > 0 {
		return fmt.Errorf("insufficient bag awakening materials")
	}
	return nil
}

// AwakenEquipmentOnce applies one awakening/promotion step atomically.
// newState is the already-updated 212-byte state; gold/shared/bag are the
// aggregated forward costs.
func (s *Store) AwakenEquipmentOnce(ctx context.Context, role int64, key string, identity []byte, space byte, slot int16, expected uint32, newState []byte, resultItem uint32, gold uint32, shared map[uint32]uint32, bag map[uint32]uint32, response []byte, now time.Time) (bool, []byte, error) {
	if key == "" || len(key) > 128 || len(identity) == 0 || len(newState) != 212 || len(response) != 8 {
		return false, nil, fmt.Errorf("invalid awakening transaction")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, nil, err
	}
	defer tx.Rollback()
	hash := sha256.Sum256(identity)
	if replayed, stored, err := awakeningReplay(ctx, tx, role, key, hash[:]); err != nil {
		return false, nil, err
	} else if replayed {
		return true, stored, nil
	}
	row, err := loadAwakeningItem(ctx, tx, role, space, slot)
	if err != nil {
		return false, nil, err
	}
	if row.template != expected {
		return false, nil, fmt.Errorf("awakening equipment changed concurrently")
	}
	if err := checkAwakeningState(row, space, slot); err != nil {
		return false, nil, err
	}
	if gold > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE wallets SET gold=gold-? WHERE character_id=? AND gold>=?`, gold, role, gold)
		if err != nil {
			return false, nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return false, nil, fmt.Errorf("insufficient awakening gold")
		}
	}
	if len(shared) > 0 {
		var account string
		if err := tx.QueryRowContext(ctx, `SELECT account FROM characters WHERE id=?`, role).Scan(&account); err != nil {
			return false, nil, err
		}
		templates := make([]uint32, 0, len(shared))
		for t := range shared {
			templates = append(templates, t)
		}
		sort.Slice(templates, func(i, j int) bool { return templates[i] < templates[j] })
		for _, t := range templates {
			count := shared[t]
			if count == 0 {
				continue
			}
			res, err := tx.ExecContext(ctx, `UPDATE account_materials_cn SET quantity=quantity-? WHERE account=? AND template=? AND quantity>=?`, count, account, t, count)
			if err != nil {
				return false, nil, err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return false, nil, fmt.Errorf("insufficient shared awakening materials")
			}
		}
	}
	for _, t := range sortedKeys32(bag) {
		if IsAccountInventorySoulCN(t) {
			if err := debitAccountInventoryTemplateCN(ctx, tx, role, t, bag[t]); err != nil {
				return false, nil, err
			}
			continue
		}
		if err := debitBagTemplate(ctx, tx, role, t, bag[t]); err != nil {
			return false, nil, err
		}
	}
	if resultItem != row.template {
		res, err := tx.ExecContext(ctx, `UPDATE items SET template=? WHERE id=? AND character_id=? AND space=? AND slot=? AND template=?`, resultItem, row.id, role, int(space), int(slot), row.template)
		if err != nil {
			return false, nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return false, nil, fmt.Errorf("awakening equipment changed concurrently")
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?)
		ON CONFLICT(item_id) DO UPDATE SET state=excluded.state,updated_at=excluded.updated_at WHERE item_growth.character_id=excluded.character_id`,
		row.id, role, newState, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return false, nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at) VALUES(?,?,?,?,?)`,
		role, key, hash[:], response, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return false, nil, err
	}
	if err := tx.Commit(); err != nil {
		return false, nil, err
	}
	return false, append([]byte(nil), response...), nil
}

// ResetAwakeningOnce clears an equipment's awakening level and returns the
// cumulative refund materials to the bag (C# ResetAwakening).
func (s *Store) ResetAwakeningOnce(ctx context.Context, role int64, key string, identity []byte, space byte, slot int16, expected uint32, refunds []catalog.AwakeningMaterial, response []byte, now time.Time) (bool, []byte, error) {
	if key == "" || len(key) > 128 || len(identity) == 0 || len(response) != 8 {
		return false, nil, fmt.Errorf("invalid awakening reset transaction")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, nil, err
	}
	defer tx.Rollback()
	hash := sha256.Sum256(identity)
	if replayed, stored, err := awakeningReplay(ctx, tx, role, key, hash[:]); err != nil {
		return false, nil, err
	} else if replayed {
		return true, stored, nil
	}
	row, err := loadAwakeningItem(ctx, tx, role, space, slot)
	if err != nil {
		return false, nil, err
	}
	if row.template != expected {
		return false, nil, fmt.Errorf("awakening equipment changed concurrently")
	}
	if err := checkAwakeningState(row, space, slot); err != nil {
		return false, nil, err
	}
	if row.state[197] == 0 {
		return false, nil, fmt.Errorf("equipment has no awakening level to reset")
	}
	for _, m := range refunds {
		if m.Count == 0 {
			continue
		}
		if m.Item == 0 {
			return false, nil, fmt.Errorf("unsupported awakening gold refund rule")
		}
		var slotRef int
		err := tx.QueryRowContext(ctx, `SELECT slot FROM stackable_items WHERE character_id=? AND template=? ORDER BY slot LIMIT 1`, role, m.Item).Scan(&slotRef)
		if err == sql.ErrNoRows {
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(slot),8)+1 FROM stackable_items WHERE character_id=?`, role).Scan(&slotRef); err != nil {
				return false, nil, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(?,?,?,?)`, role, slotRef, m.Item, m.Count); err != nil {
				return false, nil, err
			}
		} else if err != nil {
			return false, nil, err
		} else if _, err := tx.ExecContext(ctx, `UPDATE stackable_items SET quantity=quantity+? WHERE character_id=? AND slot=?`, m.Count, role, slotRef); err != nil {
			return false, nil, err
		}
	}
	reset := append([]byte(nil), row.state...)
	reset[197] = 0
	if _, err := tx.ExecContext(ctx, `INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?)
		ON CONFLICT(item_id) DO UPDATE SET state=excluded.state,updated_at=excluded.updated_at WHERE item_growth.character_id=excluded.character_id`,
		row.id, role, reset, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return false, nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at) VALUES(?,?,?,?,?)`,
		role, key, hash[:], response, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return false, nil, err
	}
	if err := tx.Commit(); err != nil {
		return false, nil, err
	}
	return false, append([]byte(nil), response...), nil
}

func sortedKeys32(m map[uint32]uint32) []uint32 {
	out := make([]uint32, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// debitAccountInventoryTemplateCN consumes a space-44 account-inventory soul
// (10415190/10415191) inside an existing transaction.
func debitAccountInventoryTemplateCN(ctx context.Context, tx *sql.Tx, role int64, template, count uint32) error {
	if count == 0 {
		return nil
	}
	var account string
	if err := tx.QueryRowContext(ctx, `SELECT account FROM characters WHERE id=?`, role).Scan(&account); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT slot,quantity FROM account_inventory_items_cn WHERE account=? AND template=? ORDER BY slot`, account, template)
	if err != nil {
		return err
	}
	type row struct {
		slot     int
		quantity uint32
	}
	var stacks []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.slot, &r.quantity); err != nil {
			rows.Close()
			return err
		}
		stacks = append(stacks, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	remaining := count
	for _, r := range stacks {
		if remaining == 0 {
			break
		}
		take := r.quantity
		if take > remaining {
			take = remaining
		}
		left := r.quantity - take
		if left == 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM account_inventory_items_cn WHERE account=? AND slot=?`, account, r.slot); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE account_inventory_items_cn SET quantity=? WHERE account=? AND slot=?`, left, account, r.slot); err != nil {
			return err
		}
		remaining -= take
	}
	if remaining > 0 {
		return fmt.Errorf("insufficient shared awakening materials")
	}
	return nil
}
