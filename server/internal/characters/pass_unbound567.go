package characters

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// CharacterPassUnbound567 returns true only when no saved state or action
// exists for this account and event. It never creates a state row or modifies
// any purchased pass. Missing tables on a brand-new store are also empty.
func (s *Store) CharacterPassUnbound567(ctx context.Context, account string, event uint32) (bool, error) {
	if account == "" || (event != 802 && event != 2698) {
		return false, errors.New("invalid pass identity")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var tableCount int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('pass_567','pass_actions_567','pass_action_payload567')").Scan(&tableCount); err != nil {
		return false, err
	}
	if tableCount == 0 {
		return true, nil
	}
	if tableCount != 3 {
		return false, errors.New("incomplete pass store")
	}
	var raw string
	err = tx.QueryRowContext(ctx, "SELECT state FROM pass_567 WHERE account=? AND event=?", account, event).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil {
		var st PassState567
		if err = json.Unmarshal([]byte(raw), &st); err != nil {
			return false, err
		}
		if st != (PassState567{}) {
			return false, nil
		}
	}
	var actionCount int
	if err = tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM pass_actions_567 WHERE account=? AND event=?)+(SELECT count(*) FROM pass_action_payload567 WHERE account=? AND event=?)", account, event, account, event).Scan(&actionCount); err != nil {
		return false, err
	}
	return actionCount == 0, nil
}
