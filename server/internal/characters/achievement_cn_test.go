package characters

import (
	"context"
	"path/filepath"
	"testing"
)

func openAchievementStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "achievement.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func insertAchievementRole(t *testing.T, s *Store, id int64, account, name string, job, level int) {
	t.Helper()
	_, err := s.db.ExecContext(context.Background(), `INSERT INTO characters(id,account,slot,name,name_key,profession,options,level,created_at,source_sha256)
 VALUES(?,?,?,?,?,?,?,?,?,?)`, id, account, id, name, name, job, []byte{0}, level, "2027-01-01", "test")
	if err != nil {
		t.Fatal(err)
	}
}

func TestAchievementSnapshotCNSeedsJobProgressAndClaims(t *testing.T) {
	s := openAchievementStore(t)
	ctx := context.Background()
	insertAchievementRole(t, s, 1, "acct-a", "甲", 3, 115)
	insertAchievementRole(t, s, 2, "acct-a", "乙", 16, 50)

	snap, err := s.AchievementSnapshotCN(ctx, "acct-a", 1, 0, 0, nil)
	if err != nil || snap == nil {
		t.Fatalf("snapshot=%v err=%v", snap, err)
	}
	if len(snap.Entries) != 767 {
		t.Fatalf("entries=%d want 767", len(snap.Entries))
	}
	if len(snap.Categories) != 6 || snap.Categories[0].ID != 1 || snap.Categories[0].Y != 0 {
		t.Fatalf("categories=%+v", snap.Categories)
	}
	if snap.Total != 0 || snap.Reputation != -1 || snap.Percent != 0 {
		t.Fatalf("fresh snapshot total=%d rep=%d pct=%v", snap.Total, snap.Reputation, snap.Percent)
	}
	// 职业 3 → 1101006 lv115;职业 16 → 1101035 lv50。这两条不在 767 目录里,
	// 但必须已经落表,后续可被目录外逻辑复用。
	var p3, p16 int
	if err = s.db.QueryRowContext(ctx, `SELECT progress FROM account_achievement_progress_cn WHERE account='acct-a' AND achievement_id=1101006`).Scan(&p3); err != nil || p3 != 115 {
		t.Fatalf("job3 progress=%d err=%v", p3, err)
	}
	if err = s.db.QueryRowContext(ctx, `SELECT progress FROM account_achievement_progress_cn WHERE account='acct-a' AND achievement_id=1101035`).Scan(&p16); err != nil || p16 != 50 {
		t.Fatalf("job16 progress=%d err=%v", p16, err)
	}

	// 造一个达标成就(目录 id 4,分类 100,门槛 10,积分 50),按单个成就领取。
	if _, err = s.db.ExecContext(ctx, `INSERT INTO account_achievement_progress_cn(account,achievement_id,progress,maximum) VALUES('acct-a',4,10,10)`); err != nil {
		t.Fatal(err)
	}
	got, err := s.AchievementSnapshotCN(ctx, "acct-a", 1, 2, 4, nil)
	if err != nil || got == nil {
		t.Fatalf("claim snapshot=%v err=%v", got, err)
	}
	if got.Total != 50 {
		t.Fatalf("claimed total=%d want 50", got.Total)
	}
	if got.Categories[1].ID != 100 || got.Categories[1].Y != 50 {
		t.Fatalf("category 100 row=%+v", got.Categories[1])
	}
	found := false
	for _, e := range got.Entries {
		if e.ID == 4 {
			found = true
			if e.Stage != 2 || e.Progress != 10 {
				t.Fatalf("entry 4=%+v", e)
			}
		}
	}
	if !found {
		t.Fatal("entry 4 missing")
	}
	if want := float32(100) / 767; got.Percent != want {
		t.Fatalf("percent=%v want %v", got.Percent, want)
	}
	// 重复领取不重复计分(claims 主键幂等)。
	again, err := s.AchievementSnapshotCN(ctx, "acct-a", 1, 2, 4, nil)
	if err != nil || again == nil || again.Total != 50 {
		t.Fatalf("again total=%v err=%v", again, err)
	}
	// 分类领取 kind=1 id=1 规范化成 100:除已领的 4 号外,还会领取已达标(lv115)
	// 的职业成就 1101006(分类 100,门槛 115,积分 5)。
	byCat, err := s.AchievementSnapshotCN(ctx, "acct-a", 1, 1, 1, nil)
	if err != nil || byCat == nil || byCat.Total != 55 {
		t.Fatalf("category claim=%v err=%v", byCat, err)
	}
	jobDone := false
	for _, e := range byCat.Entries {
		if e.ID == 1101006 {
			jobDone = e.Stage == 2 && e.Progress == 115
		}
	}
	if !jobDone {
		t.Fatal("job achievement 1101006 not claimed by category 100")
	}
}

func TestAchievementSnapshotCNRejectsInvalid(t *testing.T) {
	s := openAchievementStore(t)
	ctx := context.Background()
	insertAchievementRole(t, s, 1, "acct-a", "甲", 3, 115)
	cases := []struct {
		name string
		kind int
		id   int
		rep  *int
	}{
		{"kind out of range", 3, 0, nil},
		{"negative kind", -1, 0, nil},
		{"unknown achievement", 2, 999999, nil},
		{"bad category", 1, 600, nil},
		{"bad reputation", 0, 0, intPtr(9)},
	}
	for _, tc := range cases {
		snap, err := s.AchievementSnapshotCN(ctx, "acct-a", 1, tc.kind, tc.id, tc.rep)
		if err != nil || snap != nil {
			t.Fatalf("%s: snapshot=%v err=%v", tc.name, snap, err)
		}
	}
	// 角色不属于账号 → nil。
	if snap, err := s.AchievementSnapshotCN(ctx, "acct-b", 1, 0, 0, nil); err != nil || snap != nil {
		t.Fatalf("foreign account snapshot=%v err=%v", snap, err)
	}
}

func TestAchievementSnapshotCNReputationPersists(t *testing.T) {
	s := openAchievementStore(t)
	ctx := context.Background()
	insertAchievementRole(t, s, 1, "acct-a", "甲", 3, 115)
	snap, err := s.AchievementSnapshotCN(ctx, "acct-a", 1, 0, 0, intPtr(10))
	if err != nil || snap == nil || snap.Reputation != 10 {
		t.Fatalf("set reputation=%v err=%v", snap, err)
	}
	next, err := s.AchievementSnapshotCN(ctx, "acct-a", 1, 0, 0, nil)
	if err != nil || next == nil || next.Reputation != 10 {
		t.Fatalf("persisted reputation=%v err=%v", next, err)
	}
	// -1 清除。
	cleared, err := s.AchievementSnapshotCN(ctx, "acct-a", 1, 0, 0, intPtr(-1))
	if err != nil || cleared == nil || cleared.Reputation != -1 {
		t.Fatalf("cleared reputation=%v err=%v", cleared, err)
	}
}

func intPtr(v int) *int { return &v }
