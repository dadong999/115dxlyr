package characters

import (
	"context"
	"testing"
	"time"
)

func TestSeasonWeekExperience567(t *testing.T) {
	ctx := context.Background()
	s, role := adventureStore(t)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	st, applied, err := s.AddSeasonWeek567(ctx, 1, now, role, 100004144, 1, 0, 1, 100, 0, 100, "dungeon:local-stage1:run1")
	if err != nil || !applied || st.Experience != 100 || st.Revision != 1 {
		t.Fatalf("first credit = %+v applied=%v err=%v", st, applied, err)
	}
	if _, again, err := s.AddSeasonWeek567(ctx, 1, now, role, 100004144, 1, 0, 1, 100, 0, 100, "dungeon:local-stage1:run1"); err != nil || again {
		t.Fatalf("duplicate credit applied=%v err=%v", again, err)
	}
	if st, applied, err = s.AddSeasonWeek567(ctx, 1, now, role, 100004144, 1, 0, 1, 50, 0, 50, "dungeon:local-stage1:run2"); err != nil || !applied || st.Experience != 150 {
		t.Fatalf("second credit = %+v applied=%v err=%v", st, applied, err)
	}
	if st, applied, err = s.AddSeasonWeek567(ctx, 1, now, role, 14, 4, 2, 1, 5645, 0, 50, "raid:local-stage1:raid1"); err != nil || !applied || st.Experience != 5795 {
		t.Fatalf("raid credit = %+v applied=%v err=%v", st, applied, err)
	}
	// 经验道具仍写旧表,应该和赛季周表一起出现在 2798 快照里。
	legacyWeek := romeo567Week(now)
	if _, err = s.db.ExecContext(ctx, `INSERT INTO account_oath_xp567(account,season,source,total,week,uses,weekly) VALUES('local-stage1',1,9,77,?,1,77)`, legacyWeek); err != nil {
		t.Fatal(err)
	}
	progress, err := s.OathProgress567(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if progress.XP != 5795 || len(progress.Week) != 3 {
		t.Fatalf("weekly progress = %+v", progress)
	}
	if progress.Week[0].Source != 100004144 || progress.Week[0].Kind != 1 || progress.Week[0].Count != 2 || progress.Week[0].XP != 150 {
		t.Fatalf("dungeon week row = %+v", progress.Week[0])
	}
	if progress.Week[1].Source != 14 || progress.Week[1].Kind != 4 || progress.Week[1].Count != 1 || progress.Week[1].XP != 5645 {
		t.Fatalf("raid week row = %+v", progress.Week[1])
	}
	if progress.Week[2].Source != 9 || progress.Week[2].Kind != 6 || progress.Week[2].XP != 77 {
		t.Fatalf("legacy week row = %+v", progress.Week[2])
	}
	// 新的一周不再显示上周行,但累计经验保留。
	nextWeek := now.AddDate(0, 0, 7)
	progress, err = s.OathProgress567(ctx, nextWeek)
	if err != nil {
		t.Fatal(err)
	}
	if progress.XP != 5795 || len(progress.Week) != 0 {
		t.Fatalf("next week progress = %+v", progress)
	}
}
