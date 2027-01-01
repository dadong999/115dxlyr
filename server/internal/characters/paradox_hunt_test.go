package characters

import (
	"errors"
	"testing"
	"time"
)

func TestParadoxHuntFatigueRollbackAndDayBoundary(t *testing.T) {
	s, role := boosterStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 29, 21, 59, 59, 0, time.UTC)
	if _, err := s.db.ExecContext(ctx, "UPDATE characters SET fatigue=15 WHERE id=?", role); err != nil {
		t.Fatal(err)
	}
	stale, err := s.ParadoxState(ctx, role, now)
	if err != nil {
		t.Fatal(err)
	}
	hunt := func(key string, at time.Time) (ParadoxHuntResult, error) {
		return s.HuntParadoxOnce(ctx, role, key, make([]byte, 8), at)
	}
	if _, err = hunt("s:1", now); !errors.Is(err, ErrFatigueExhausted) {
		t.Fatalf("low fatigue %v", err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE characters SET fatigue=156 WHERE id=?", role); err != nil {
		t.Fatal(err)
	}
	if r, err := hunt("s:1", now); err != nil || r.Count != 1 || r.FatigueUsed != 16 || r.Replayed {
		t.Fatalf("retry after failure %+v %v", r, err)
	}
	if err = s.ParadoxSave(ctx, role, stale); err != nil {
		t.Fatal(err)
	}
	if r, err := hunt("s:2", now); err != nil || r.Count != 2 || r.FatigueUsed != 32 {
		t.Fatalf("stale board overwrote hunt %+v %v", r, err)
	}
	tomorrow := now.Add(time.Second)
	if r, err := hunt("s:3", tomorrow); err != nil || r.Count != 1 || r.FatigueUsed != 48 {
		t.Fatalf("quota at UTC+8 06:00 %+v %v", r, err)
	}
	if r, err := hunt("s:2", tomorrow); err != nil || !r.Replayed || r.Count != 1 || r.FatigueUsed != 48 {
		t.Fatalf("late replay %+v %v", r, err)
	}
}
