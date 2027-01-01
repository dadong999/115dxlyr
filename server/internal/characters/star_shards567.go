package characters

import (
	"context"
	"database/sql"
	"fmt"
)

const CommonStarShard567 uint32 = 10415214
const FirstStarShard567 uint32 = 10415215

// The 56.7.15 PVF primercollection.cos [max piece] is 9999.
const StarShardLimit567 uint32 = 9999

func IsStarShard567(id uint32) bool {
	return id >= CommonStarShard567 && id < FirstStarShard567+12
}

func migrateStarShards567(ctx context.Context, tx *sql.Tx, role int64) error {
	if role <= 0 {
		return fmt.Errorf("invalid star shard role")
	}
	if _, err := explorerAccount(ctx, tx, role); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS star_shards567(role INTEGER NOT NULL,template INTEGER NOT NULL CHECK(template BETWEEN 10415215 AND 10415226),total INTEGER NOT NULL CHECK(typeof(total)='integer' AND total>=0),PRIMARY KEY(role,template))"); err != nil {
		return err
	}
	// Keep common shards separate; do not copy or divide among twelve sets.
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS star_common_shards567(role INTEGER PRIMARY KEY,total INTEGER NOT NULL CHECK(typeof(total)='integer' AND total>=0))"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO star_common_shards567(role,total) SELECT character_id,sum(quantity) FROM stackable_items WHERE character_id=? AND template=? GROUP BY character_id ON CONFLICT(role) DO UPDATE SET total=total+excluded.total", role, CommonStarShard567); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND template=?", role, CommonStarShard567); err != nil {
		return err
	}
	// Only transfer the role's live bag. Account stores have no proven role
	// attribution. Atomically deleting these rows makes this idempotent.
	if _, err := tx.ExecContext(ctx, "INSERT INTO star_shards567(role,template,total) SELECT character_id,template,sum(quantity) FROM stackable_items WHERE character_id=? AND template BETWEEN ? AND ? GROUP BY character_id,template ON CONFLICT(role,template) DO UPDATE SET total=total+excluded.total", role, FirstStarShard567, FirstStarShard567+11); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND template BETWEEN ? AND ?", role, FirstStarShard567, FirstStarShard567+11)
	return err
}

func creditStarShard567(ctx context.Context, tx *sql.Tx, role int64, template, quantity uint32) error {
	if !IsStarShard567(template) || quantity == 0 {
		return fmt.Errorf("invalid star shard credit")
	}
	if err := migrateStarShards567(ctx, tx, role); err != nil {
		return err
	}
	if template == CommonStarShard567 {
		_, err := tx.ExecContext(ctx, "INSERT INTO star_common_shards567(role,total) VALUES(?,?) ON CONFLICT(role) DO UPDATE SET total=total+excluded.total", role, quantity)
		return err
	}
	// Spending frees headroom and exposes surplus again. Never destroy surplus.
	_, err := tx.ExecContext(ctx, "INSERT INTO star_shards567(role,template,total) VALUES(?,?,?) ON CONFLICT(role,template) DO UPDATE SET total=total+excluded.total", role, template, quantity)
	return err
}

func debitStarShard567(ctx context.Context, tx *sql.Tx, role int64, template, quantity uint32) error {
	if !IsStarShard567(template) || template == CommonStarShard567 || quantity == 0 || quantity > StarShardLimit567 {
		return fmt.Errorf("invalid star shard debit")
	}
	if err := migrateStarShards567(ctx, tx, role); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE star_shards567 SET total=total-? WHERE role=? AND template=? AND total>=?", quantity, role, template, quantity)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("insufficient star shard balance")
	}
	return nil
}

// All thirteen balances come from a single committed role transaction.
// The common balance is not distributed over the twelve set-specific rows.
func (s *Store) StarShardSnapshotCounts567(ctx context.Context, role int64) ([12]uint32, uint32, error) {
	var out [12]uint32
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, 0, err
	}
	defer tx.Rollback()
	if err = migrateStarShards567(ctx, tx, role); err != nil {
		return out, 0, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT template,min(total,?) FROM star_shards567 WHERE role=?", StarShardLimit567, role)
	if err != nil {
		return out, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, n uint32
		if err = rows.Scan(&id, &n); err != nil {
			return out, 0, err
		}
		if id < FirstStarShard567 || id >= FirstStarShard567+12 {
			return out, 0, fmt.Errorf("invalid star shard identity")
		}
		out[id-FirstStarShard567] = n
	}
	if err = rows.Err(); err != nil {
		return out, 0, err
	}
	if err = rows.Close(); err != nil {
		return out, 0, err
	}
	var common uint32
	if err = tx.QueryRowContext(ctx, "SELECT coalesce((SELECT min(total,?) FROM star_common_shards567 WHERE role=?),0)", StarShardLimit567, role).Scan(&common); err != nil {
		return out, 0, err
	}
	return out, common, tx.Commit()
}

func (s *Store) StarShardCounts567(ctx context.Context, role int64) ([12]uint32, error) {
	rows, _, e := s.StarShardSnapshotCounts567(ctx, role)
	return rows, e
}

func (s *Store) CommonStarShardCount567(ctx context.Context, role int64) (uint32, error) {
	_, common, e := s.StarShardSnapshotCounts567(ctx, role)
	return common, e
}
