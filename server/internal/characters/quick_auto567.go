package characters

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
)

const quickAutoSchema567 = `CREATE TABLE IF NOT EXISTS quick_auto_options567(
 account TEXT NOT NULL,role INTEGER NOT NULL,option_group INTEGER NOT NULL CHECK(option_group IN(12,13,26)),
 entries BLOB NOT NULL CHECK(length(entries)%4=0),
 PRIMARY KEY(account,role,option_group))`

func QuickAutoShape567(scope, group byte) uint16 {
	if scope == 0 && group == 12 {
		return 10
	}
	if scope == 0 && group == 13 {
		return 3
	}
	if scope <= 1 && group == 26 {
		return 1
	}
	return 0
}
func encodeQuickAuto567(scope, group byte, rows map[uint16]uint16) ([]byte, error) {
	cap := QuickAutoShape567(scope, group)
	if cap == 0 || len(rows) > int(cap) {
		return nil, fmt.Errorf("invalid quick option extent")
	}
	b := []byte{}
	for k := range rows {
		if k >= cap {
			return nil, fmt.Errorf("invalid quick option key")
		}
	}
	for k := uint16(0); k < cap; k++ {
		if v, ok := rows[k]; ok {
			b = binary.LittleEndian.AppendUint16(b, k)
			b = binary.LittleEndian.AppendUint16(b, v)
		}
	}
	return b, nil
}
func decodeQuickAuto567(scope, group byte, b []byte) (map[uint16]uint16, error) {
	cap := QuickAutoShape567(scope, group)
	if cap == 0 || len(b)%4 != 0 || len(b) > int(cap)*4 {
		return nil, fmt.Errorf("invalid saved quick option extent")
	}
	rows := map[uint16]uint16{}
	for n := 0; n < len(b); n += 4 {
		k, v := binary.LittleEndian.Uint16(b[n:]), binary.LittleEndian.Uint16(b[n+2:])
		if _, exists := rows[k]; exists || k >= cap {
			return nil, fmt.Errorf("invalid duplicate quick option")
		}
		rows[k] = v
	}
	return rows, nil
}
func quickAutoOwner567(ctx context.Context, tx *sql.Tx, role int64, scope byte) (string, int64, error) {
	account, e := accountForCera(ctx, tx, role)
	if e != nil {
		return "", 0, e
	}
	if scope == 1 {
		return account, 0, nil
	}
	return account, role, nil
}
func readQuickAuto567(ctx context.Context, tx *sql.Tx, role int64, scope, group byte) (map[uint16]uint16, bool, error) {
	if QuickAutoShape567(scope, group) == 0 {
		return nil, false, fmt.Errorf("unknown quick option group")
	}
	account, owner, e := quickAutoOwner567(ctx, tx, role, scope)
	if e != nil {
		return nil, false, e
	}
	var b []byte
	e = tx.QueryRowContext(ctx, "SELECT entries FROM quick_auto_options567 WHERE account=? AND role=? AND option_group=?", account, owner, group).Scan(&b)
	if e == nil {
		v, e := decodeQuickAuto567(scope, group, b)
		return v, true, e
	}
	if e != sql.ErrNoRows {
		return nil, false, e
	}
	// Preserve actual inherited options if present; no new setting is inferred
	// from defaults, screenshots or an unrelated group.
	if scope == 1 {
		var exists bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE name='legacy_account_scoped_option')").Scan(&exists); e != nil || !exists {
			return nil, false, e
		}
		old, e := legacyAccountOwner(ctx, tx, account)
		if e != nil || old == 0 {
			return nil, false, e
		}
		e = tx.QueryRowContext(ctx, "SELECT entries FROM legacy_account_scoped_option WHERE account_id=? AND option_group=?", old, group).Scan(&b)
		if e == sql.ErrNoRows {
			return nil, false, nil
		}
		if e != nil {
			return nil, false, e
		}
		v, e := decodeQuickAuto567(scope, group, b)
		return v, true, e
	}
	var exists bool
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE name='legacy_character_client_option')").Scan(&exists); e != nil || !exists {
		return nil, false, e
	}
	rows, e := tx.QueryContext(ctx, "SELECT option_key,option_value FROM legacy_character_client_option WHERE character_id=? AND option_group=?", owner, group)
	if e != nil {
		return nil, false, e
	}
	defer rows.Close()
	values := map[uint16]uint16{}
	for rows.Next() {
		var k, v uint16
		if e = rows.Scan(&k, &v); e != nil {
			return nil, false, e
		}
		if _, dup := values[k]; dup || k >= QuickAutoShape567(scope, group) {
			return nil, false, fmt.Errorf("invalid inherited quick option")
		}
		values[k] = v
	}
	return values, len(values) > 0, rows.Err()
}
func (s *Store) QuickAutoOptions567(ctx context.Context, role int64, scope, group byte) (map[uint16]uint16, bool, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, false, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, quickAutoSchema567); e != nil {
		return nil, false, e
	}
	rows, present, e := readQuickAuto567(ctx, tx, role, scope, group)
	if e != nil {
		return nil, false, e
	}
	return rows, present, tx.Commit()
}
func (s *Store) SaveQuickAutoOptions567(ctx context.Context, role int64, scope, group byte, delta map[uint16]uint16) (map[uint16]uint16, error) {
	if _, e := encodeQuickAuto567(scope, group, delta); e != nil {
		return nil, e
	}
	if scope == 0 && len(delta) == 0 {
		return nil, fmt.Errorf("empty character quick option delta")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, quickAutoSchema567); e != nil {
		return nil, e
	}
	account, owner, e := quickAutoOwner567(ctx, tx, role, scope)
	if e != nil {
		return nil, e
	}
	rows, _, e := readQuickAuto567(ctx, tx, role, scope, group)
	if e != nil {
		return nil, e
	}
	if rows == nil {
		rows = map[uint16]uint16{}
	}
	// Empty account group26 is an explicit no-change sparse delta, not a
	// reset. This matches old Cn110PreferenceReplayR146's INSERT OR IGNORE.
	for k, v := range delta {
		rows[k] = v
	}
	b, e := encodeQuickAuto567(scope, group, rows)
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO quick_auto_options567(account,role,option_group,entries) VALUES(?,?,?,?) ON CONFLICT(account,role,option_group) DO UPDATE SET entries=excluded.entries", account, owner, group, b); e != nil {
		return nil, e
	}
	return rows, tx.Commit()
}
