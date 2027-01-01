package characters

import "testing"

func TestExplorerBenefitHighWaterByAccount(t *testing.T) {
	s, role := boosterStore(t)
	ctx := t.Context()
	second, err := s.Create(ctx, "SameRoster", 16, make([]byte, 12))
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Create(ctx, "OtherRoster", 16, make([]byte, 12))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE characters SET account='other' WHERE id=?", other.ID); err != nil {
		t.Fatal(err)
	}
	for i, xp := range map[int64]uint64{role: 10, second.ID: 30, other.ID: 700} {
		if _, err = s.db.ExecContext(ctx, "INSERT INTO experience(character_id,total) VALUES(?,?) ON CONFLICT(character_id) DO UPDATE SET total=excluded.total", i, xp); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id int64, want uint64) {
		t.Helper()
		if got, err := s.ExplorerBenefitExperience(ctx, id); err != nil || got != want {
			t.Fatalf("role %d got %d want %d: %v", id, got, want, err)
		}
	}
	check(role, 40)
	check(other.ID, 700)
	var count int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name='explorer_native_contribution'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("unexpected wallet initialization: %d %v", count, err)
	}
	if _, err = s.db.ExecContext(ctx, explorerWalletSchema); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, `INSERT INTO explorer_native_contribution(account,character_id,experience) VALUES
        ('local-stage1',?,40),('local-stage1',?,20),('other',?,800)`, role, second.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	check(role, 70)
	check(second.ID, 70)
	check(other.ID, 800)
	var prior int
	if err = s.db.QueryRowContext(ctx, "SELECT experience FROM explorer_native_contribution WHERE character_id=?", second.ID).Scan(&prior); err != nil || prior != 20 {
		t.Fatalf("settlement consumed wallet checkpoint: %d %v", prior, err)
	}
}
