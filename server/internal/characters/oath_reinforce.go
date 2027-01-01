package characters

import (
	"context"
	"database/sql"
	"fmt"
)

// OathReinforceState567 returns the 11-byte CN oath reinforcement state:
// [level (0..9), 0, 9 ability-type choices]. Missing rows return all zeroes,
// which is the reference "unreinforced" default.
func (s *Store) OathReinforceState567(ctx context.Context, role int64) ([11]byte, error) {
	var out [11]byte
	if s == nil || role <= 0 {
		return out, nil
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT 1 FROM sqlite_master WHERE type='table' AND name='character_oath_reinforce'").Scan(&exists); err == sql.ErrNoRows {
		return out, nil
	} else if err != nil {
		return out, err
	}
	var level int64
	var choices []byte
	err := s.db.QueryRowContext(ctx, `SELECT level, choices FROM character_oath_reinforce WHERE character_id=?`, role).Scan(&level, &choices)
	if err == sql.ErrNoRows {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if level < 0 || level > 9 || len(choices) != 9 {
		return out, nil
	}
	out[0] = byte(level)
	copy(out[2:], choices)
	return out, nil
}

// OpenOathReinforce567 creates the reference-compatible table if absent.
func (s *Store) OpenOathReinforce567(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS character_oath_reinforce(
		character_id INTEGER PRIMARY KEY,
		level INTEGER NOT NULL CHECK(level BETWEEN 0 AND 9),
		choices BLOB NOT NULL CHECK(length(choices)=9))`)
	return err
}

// SetOathReinforce567 writes the reinforcement level/choices atomically.
func (s *Store) SetOathReinforce567(ctx context.Context, role int64, level byte, choices [9]byte) error {
	if s == nil || role <= 0 || level > 9 {
		return sql.ErrNoRows
	}
	if err := s.OpenOathReinforce567(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO character_oath_reinforce(character_id,level,choices) VALUES(?,?,?)
		ON CONFLICT(character_id) DO UPDATE SET level=excluded.level, choices=excluded.choices`, role, int(level), choices[:])
	return err
}

// OathReinforceMaterial567 is one non-gold material requirement.
type OathReinforceMaterial567 struct {
	Template uint32
	Count    uint32
}

// ReinforceOath567 advances the worn oath one reinforcement level in a single
// transaction. Gold and materials (stackable slots) are debited atomically
// with the new level and ability choice. Only the next level is accepted.
func (s *Store) ReinforceOath567(ctx context.Context, role int64, item uint32, level int, ability byte, gold uint32, materials []OathReinforceMaterial567) ([11]byte, error) {
	var out [11]byte
	if s == nil || role <= 0 || item == 0 || level < 1 || level > 9 || ability == 0 {
		return out, fmt.Errorf("invalid oath reinforcement request")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var worn uint32
	if err = tx.QueryRowContext(ctx, `SELECT template FROM items WHERE character_id=? AND space=3 AND slot=49`, role).Scan(&worn); err != nil {
		return out, fmt.Errorf("未装备誓约")
	}
	if worn != item {
		return out, fmt.Errorf("誓约装备已变化")
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS character_oath_reinforce(
		character_id INTEGER PRIMARY KEY,
		level INTEGER NOT NULL CHECK(level BETWEEN 0 AND 9),
		choices BLOB NOT NULL CHECK(length(choices)=9))`); err != nil {
		return out, err
	}
	cur := 0
	var choices [9]byte
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT level, choices FROM character_oath_reinforce WHERE character_id=?`, role).Scan(&cur, &raw)
	if err != nil && err != sql.ErrNoRows {
		return out, err
	}
	if err == nil {
		if len(raw) != 9 {
			return out, fmt.Errorf("invalid oath reinforcement state")
		}
		copy(choices[:], raw)
	}
	if cur+1 != level {
		return out, fmt.Errorf("只能逐级强化誓约")
	}
	if gold > 0 {
		res, e := tx.ExecContext(ctx, `UPDATE wallets SET gold=gold-? WHERE character_id=? AND gold>=?`, gold, role, gold)
		if e != nil {
			return out, e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return out, fmt.Errorf("金币不足")
		}
	}
	for _, m := range materials {
		if m.Template == 0 || m.Count == 0 {
			return out, fmt.Errorf("invalid oath material")
		}
		need := int64(m.Count)
		type slotRow struct {
			slot int64
			qty  int64
		}
		var rows []slotRow
		q, e := tx.QueryContext(ctx, `SELECT slot, quantity FROM stackable_items WHERE character_id=? AND template=? AND quantity>0 ORDER BY slot`, role, m.Template)
		if e != nil {
			return out, e
		}
		for q.Next() {
			var r slotRow
			if e = q.Scan(&r.slot, &r.qty); e != nil {
				q.Close()
				return out, e
			}
			rows = append(rows, r)
		}
		if e = q.Close(); e != nil {
			return out, e
		}
		var total int64
		for _, r := range rows {
			total += r.qty
		}
		if total < need {
			return out, fmt.Errorf("材料不足")
		}
		for _, r := range rows {
			if need == 0 {
				break
			}
			take := r.qty
			if take > need {
				take = need
			}
			left := r.qty - take
			if left == 0 {
				if _, e = tx.ExecContext(ctx, `DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=?`, role, r.slot, m.Template); e != nil {
					return out, e
				}
			} else {
				if _, e = tx.ExecContext(ctx, `UPDATE stackable_items SET quantity=? WHERE character_id=? AND slot=? AND template=?`, left, role, r.slot, m.Template); e != nil {
					return out, e
				}
			}
			need -= take
		}
	}
	choices[level-1] = ability
	if _, err = tx.ExecContext(ctx, `INSERT INTO character_oath_reinforce(character_id,level,choices) VALUES(?,?,?)
		ON CONFLICT(character_id) DO UPDATE SET level=excluded.level, choices=excluded.choices`, role, level, choices[:]); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	out[0] = byte(level)
	copy(out[2:], choices[:])
	return out, nil
}
