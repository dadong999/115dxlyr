package characters

import (
	"context"
	"database/sql"
	"errors"
)

// 10348799.stk has [purchase limit] character accumulate 12. Each
// purchased box consumes one unit, independent of openings or bag moves.
const (
	AbyssScaleBox   uint32 = 10348799
	AbyssScaleLimit uint32 = 12
)

var ErrAbyssScaleLimit = errors.New("abyss scale character purchase limit reached")

const abyssScaleShopSchema = `CREATE TABLE IF NOT EXISTS abyss_scale_shop(
 character_id INTEGER PRIMARY KEY REFERENCES characters(id) ON DELETE CASCADE,
 bought INTEGER NOT NULL CHECK(bought BETWEEN 0 AND 12))`

func reserveAbyssScale(ctx context.Context, tx *sql.Tx, role int64, count uint32) error {
	if count == 0 || count > AbyssScaleLimit {
		return ErrAbyssScaleLimit
	}
	if _, err := tx.ExecContext(ctx, abyssScaleShopSchema); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO abyss_scale_shop(character_id,bought) VALUES(?,?)
 ON CONFLICT(character_id) DO UPDATE SET bought=bought+excluded.bought
 WHERE bought+excluded.bought<=?`, role, count, AbyssScaleLimit)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrAbyssScaleLimit
	}
	return nil
}

func (s *Store) AbyssScaleBought(ctx context.Context, role int64) (uint32, error) {
	if _, err := s.db.ExecContext(ctx, abyssScaleShopSchema); err != nil {
		return 0, err
	}
	var n uint32
	err := s.db.QueryRowContext(ctx, "SELECT bought FROM abyss_scale_shop WHERE character_id=?", role).Scan(&n)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return n, err
}
