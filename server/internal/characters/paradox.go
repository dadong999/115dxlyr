package characters

import (
	"context"
	"fmt"
	"time"
)

// Keep hunt receipts separate from the account's 56.7.15 board.
type ParadoxState struct {
	HuntCount int
	HuntDay   string
}

const paradoxSchema = `CREATE TABLE IF NOT EXISTS paradox_state(
 character_id INTEGER PRIMARY KEY,
 hunt_count INTEGER NOT NULL DEFAULT 0,
 hunt_day TEXT NOT NULL DEFAULT '')`

// The daily hunt resets at 06:00 China time.
func ParadoxDayKey(now time.Time) string {
	return now.In(time.FixedZone("UTC+8", 8*3600)).Add(-6 * time.Hour).Format("2006-01-02")
}
func (s *Store) ParadoxState(ctx context.Context, role int64, now time.Time) (ParadoxState, error) {
	var st ParadoxState
	err := s.ParadoxSave(ctx, role, ParadoxState{HuntDay: ParadoxDayKey(now)})
	if err != nil {
		return st, err
	}
	err = s.db.QueryRowContext(ctx, "SELECT hunt_count,hunt_day FROM paradox_state WHERE character_id=?", role).Scan(&st.HuntCount, &st.HuntDay)
	return st, err
}

// Do not overwrite a newer day or decrement an already-committed hunt.
func (s *Store) ParadoxSave(ctx context.Context, role int64, st ParadoxState) error {
	if role <= 0 || st.HuntDay == "" || st.HuntCount < 0 || st.HuntCount > ParadoxHuntDailyQuota {
		return fmt.Errorf("invalid hunt state")
	}
	if _, err := s.db.ExecContext(ctx, paradoxSchema); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO paradox_state(character_id,hunt_count,hunt_day) VALUES(?,?,?)
 ON CONFLICT(character_id) DO UPDATE SET hunt_count=excluded.hunt_count,hunt_day=excluded.hunt_day
 WHERE excluded.hunt_day>hunt_day OR (excluded.hunt_day=hunt_day AND excluded.hunt_count>hunt_count)`, role, st.HuntCount, st.HuntDay)
	return err
}
