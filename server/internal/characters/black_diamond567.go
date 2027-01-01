package characters

import (
	"context"
	"database/sql"
	"time"
)

const BlackDiamondPremium567 byte = 56
const blackDiamondBase567 uint16 = 156
const blackDiamondBonus567 uint16 = 32

func (s *Store) EnableBlackDiamond567() { s.blackDiamond567 = true }

func blackDiamondUntilTx567(ctx context.Context, tx *sql.Tx, account string) (int64, error) {
	var has bool
	if e := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='legacy_account_black_diamond')").Scan(&has); e != nil || !has {
		return 0, e
	}
	old, e := legacyAccountOwner(ctx, tx, account)
	if e != nil || old == 0 {
		return 0, e
	}
	var until int64
	e = tx.QueryRowContext(ctx, "SELECT coalesce(max(until_seconds),0) FROM legacy_account_black_diamond WHERE account_id=?", old).Scan(&until)
	return until, e
}

func (s *Store) BlackDiamondUntil567(ctx context.Context, role int64) (int64, error) {
	if !s.blackDiamond567 {
		return 0, nil
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	var account string
	e = tx.QueryRowContext(ctx, "SELECT account FROM characters WHERE id=? AND account<>'' AND account NOT LIKE 'deleted:%'", role).Scan(&account)
	if e == sql.ErrNoRows {
		return 0, nil
	}
	if e != nil {
		return 0, e
	}
	return blackDiamondUntilTx567(ctx, tx, account)
}

// Update recognized base/cap rows only. Never reset fatigue_used or add 32
// to 188. Expired entitlement removes the cap without restoring spent points.
func (s *Store) syncBlackDiamondFatigue567(ctx context.Context, tx *sql.Tx, now time.Time) error {
	if !s.blackDiamond567 {
		return nil
	}
	if _, e := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS black_diamond_fatigue_owner567(character_id INTEGER PRIMARY KEY)"); e != nil {
		return e
	}
	rs, e := tx.QueryContext(ctx, "SELECT DISTINCT account FROM characters WHERE account<>'' AND account NOT LIKE 'deleted:%'")
	if e != nil {
		return e
	}
	var accounts []string
	for rs.Next() {
		var account string
		if e = rs.Scan(&account); e != nil {
			rs.Close()
			return e
		}
		accounts = append(accounts, account)
	}
	e = rs.Err()
	rs.Close()
	if e != nil {
		return e
	}
	for _, account := range accounts {
		until, e := blackDiamondUntilTx567(ctx, tx, account)
		if e != nil {
			return e
		}
		if until > now.Unix() {
			_, e = tx.ExecContext(ctx, "INSERT OR IGNORE INTO black_diamond_fatigue_owner567 SELECT id FROM characters WHERE account=? AND fatigue IN (156,188) AND bonus_fatigue=0", account)
			if e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, "UPDATE characters SET fatigue=188 WHERE account=? AND fatigue BETWEEN 156 AND 188 AND id IN (SELECT character_id FROM black_diamond_fatigue_owner567)", account); e != nil {
				return e
			}
		} else {
			if _, e = tx.ExecContext(ctx, "UPDATE characters SET fatigue=max(156,fatigue_used) WHERE account=? AND fatigue BETWEEN 156 AND 188 AND id IN (SELECT character_id FROM black_diamond_fatigue_owner567)", account); e != nil {
				return e
			}
		}
	}
	return nil
}

func blackDiamondRosterFatigue567(r Role) (uint16, uint16) {
	if r.Fatigue != blackDiamondBase567+blackDiamondBonus567 {
		return 0, 0
	}
	// The current client's confirmed standard is bonus-first consumption.
	bonusUsed := min(r.FatigueUsed, blackDiamondBonus567)
	baseUsed := r.FatigueUsed - bonusUsed
	return blackDiamondBase567 - min(baseUsed, blackDiamondBase567), blackDiamondBonus567 - bonusUsed
}
