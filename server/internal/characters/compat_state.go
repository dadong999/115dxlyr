package characters

import (
	"context"
	"database/sql"
)

// compatStateSchema is a single key/value table shared by the small CN 115
// compatibility features (cube contract, NPC favor, roster background, skin
// slot, wish list, weiyang funding, skill preferences, ...). Each row is a
// per-character opaque blob, so adding a feature needs no schema migration.
const compatStateSchema = `CREATE TABLE IF NOT EXISTS compat_state_cn(
character_id INTEGER NOT NULL,
key TEXT NOT NULL,
value BLOB NOT NULL,
PRIMARY KEY(character_id, key))`

// CompatRead returns the stored blob for (character, key). found is false when
// no row exists. Callers treat the blob as opaque JSON/bytes.
func (s *Store) CompatRead(ctx context.Context, character int64, key string) ([]byte, bool, error) {
	if _, e := s.db.ExecContext(ctx, compatStateSchema); e != nil {
		return nil, false, e
	}
	var value []byte
	e := s.db.QueryRowContext(ctx, `SELECT value FROM compat_state_cn WHERE character_id=? AND key=?`, character, key).Scan(&value)
	if e == sql.ErrNoRows {
		return nil, false, nil
	}
	if e != nil {
		return nil, false, e
	}
	return value, true, nil
}

// CompatWrite inserts or replaces the blob for (character, key).
func (s *Store) CompatWrite(ctx context.Context, character int64, key string, value []byte) error {
	if _, e := s.db.ExecContext(ctx, compatStateSchema); e != nil {
		return e
	}
	_, e := s.db.ExecContext(ctx, `INSERT INTO compat_state_cn(character_id,key,value) VALUES(?,?,?) ON CONFLICT(character_id,key) DO UPDATE SET value=excluded.value`, character, key, value)
	return e
}

// CompatDelete drops the stored blob for (character, key).
func (s *Store) CompatDelete(ctx context.Context, character int64, key string) error {
	if _, e := s.db.ExecContext(ctx, compatStateSchema); e != nil {
		return e
	}
	_, e := s.db.ExecContext(ctx, `DELETE FROM compat_state_cn WHERE character_id=? AND key=?`, character, key)
	return e
}

// CompatReadAny mirrors CompatRead for keys that are shared at account level
// (stored under character_id 0 by the compat handlers).
func (s *Store) CompatReadAny(ctx context.Context, character int64, key string) ([]byte, bool, error) {
	return s.CompatRead(ctx, character, key)
}
