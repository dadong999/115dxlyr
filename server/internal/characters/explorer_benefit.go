package characters

import (
	"context"
	"database/sql"
)

// ExplorerBenefitExperience uses the same high-water contributions as
// syncExplorerWallet without awarding points or creating wallet tables.
// An account that never enabled the wallet derives its level from its own
// roster. Counting max per role also includes gains since the last sync.
func (s *Store) ExplorerBenefitExperience(ctx context.Context, role int64) (uint64, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	account, err := explorerAccount(ctx, tx, role)
	if err != nil {
		return 0, err
	}
	var native bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='explorer_native_contribution')").Scan(&native); err != nil {
		return 0, err
	}
	const roster = `SELECT c.id AS role,coalesce(x.total,0) AS amount
        FROM characters c LEFT JOIN experience x ON x.character_id=c.id WHERE c.account=?1`
	rows := roster
	if native {
		rows += ` UNION ALL SELECT character_id,experience FROM explorer_native_contribution WHERE account=?1`
	}
	var xp uint64
	err = tx.QueryRowContext(ctx, `SELECT coalesce(sum(best),0) FROM (
        SELECT max(amount) AS best FROM (`+rows+`) GROUP BY role)`, account).Scan(&xp)
	if err != nil {
		return 0, err
	}
	return xp, tx.Commit()
}

// RecordedClearGain keeps N35 consistent after a reconnect, even if the
// original clear pushed the role or its explorer club into the next level.
func (s *Store) RecordedClearGain(ctx context.Context, role int64, key string) (uint32, error) {
	var gain uint32
	err := s.db.QueryRowContext(ctx, "SELECT experience_delta FROM gameplay_events WHERE event_key=? AND character_id=?", key, role).Scan(&gain)
	return gain, err
}
