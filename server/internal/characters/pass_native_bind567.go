package characters

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// NativePassProfile567 returns the durable bound character and current roster
// slot. No purchase, receipt, or progress state is created by a read.
func (s *Store) NativePassProfile567(ctx context.Context, p *PassPlan567) (PassState567, uint16, error) {
	var st PassState567
	if p == nil || (p.ID != 802 && p.ID != 2698) {
		return st, 0, fmt.Errorf("invalid native character pass")
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return st, 0, e
	}
	defer tx.Rollback()
	var raw string
	e = tx.QueryRowContext(ctx, "SELECT state FROM pass_567 WHERE account='local-stage1' AND event=?", p.ID).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return st, 0, nil
	}
	if e != nil {
		return st, 0, e
	}
	if e = json.Unmarshal([]byte(raw), &st); e != nil {
		return st, 0, e
	}
	if st.Role == 0 {
		return st, 0, nil
	}
	var slot uint16
	var job, level uint32
	var options []byte
	e = tx.QueryRowContext(ctx, "SELECT slot,profession,level,options FROM characters WHERE account='local-stage1' AND id=?", st.Role).Scan(&slot, &job, &level, &options)
	if e != nil {
		return st, 0, e
	}
	if slot >= ExpandedCharacterSlots || job != p.Job || uint32(CreationGrowth(options)) != p.Growth || level < p.MinLevel {
		return st, 0, ErrPassRole567
	}
	return st, slot, nil
}

// BindNativePassSlot567 commits only an explicit client C681 designation.
// Resolve the zero-based roster slot under the same transaction, not the
// currently selected actor or an untrusted client-supplied character ID.
// The current native confirmation expressly prohibits a second designation.
func (s *Store) BindNativePassSlot567(ctx context.Context, p *PassPlan567, slot uint16) (PassState567, error) {
	var st PassState567
	if p == nil || (p.ID != 802 && p.ID != 2698) || slot >= ExpandedCharacterSlots {
		return st, fmt.Errorf("invalid designation")
	}
	if e := s.OpenPass567(ctx); e != nil {
		return st, e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return st, e
	}
	defer tx.Rollback()
	var role int64
	var job, level uint32
	var options []byte
	e = tx.QueryRowContext(ctx, "SELECT id,profession,level,options FROM characters WHERE account='local-stage1' AND slot=?", slot).Scan(&role, &job, &level, &options)
	if errors.Is(e, sql.ErrNoRows) {
		return st, ErrPassRole567
	}
	if e != nil {
		return st, e
	}
	if role <= 0 || job != p.Job || uint32(CreationGrowth(options)) != p.Growth || level < p.MinLevel {
		return st, ErrPassRole567
	}
	var raw string
	e = tx.QueryRowContext(ctx, `INSERT INTO pass_567(account,event,state) VALUES('local-stage1',?,'{}') ON CONFLICT(account,event) DO UPDATE SET state=state RETURNING state`, p.ID).Scan(&raw)
	if e != nil {
		return st, e
	}
	if e = json.Unmarshal([]byte(raw), &st); e != nil {
		return st, e
	}
	if st.Role == role {
		return st, nil
	}
	if st != (PassState567{}) {
		return st, ErrPassBound567
	}
	var actions int
	e = tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM pass_actions_567 WHERE account='local-stage1' AND event=?)+(SELECT count(*) FROM pass_action_payload567 WHERE account='local-stage1' AND event=?)", p.ID, p.ID).Scan(&actions)
	if e != nil {
		return st, e
	}
	if actions != 0 {
		return st, ErrPassBound567
	}
	st.Role = role
	encoded, e := json.Marshal(st)
	if e != nil {
		return st, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE pass_567 SET state=? WHERE account='local-stage1' AND event=?", string(encoded), p.ID); e != nil {
		return st, e
	}
	// Designation itself has no visit, purchase, material debit or reward.
	// The existing eligible-role login path records attendance later.
	return st, tx.Commit()
}

// Protect the native designation from deletion without touching other roles.
func passRoleDeletionLocked567(ctx context.Context, tx *sql.Tx, role int64) (bool, error) {
	var n int
	if e := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='pass_567'").Scan(&n); e != nil {
		return false, e
	}
	if n == 0 {
		return false, nil
	}
	rows, e := tx.QueryContext(ctx, "SELECT state FROM pass_567 WHERE account='local-stage1' AND event IN (802,2698)")
	if e != nil {
		return false, e
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var st PassState567
		if e = rows.Scan(&raw); e != nil {
			return false, e
		}
		if e = json.Unmarshal([]byte(raw), &st); e != nil {
			return false, e
		}
		if st.Role == role {
			return true, nil
		}
	}
	return false, rows.Err()
}
