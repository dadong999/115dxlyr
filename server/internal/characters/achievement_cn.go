package characters

import (
	"context"
	"database/sql"
	"time"

	"dnflocal/internal/catalog"
)

// 成就系统(账号级,CN115 版)存档。对照 C# Cn115Achievements / SqliteDungeonLifeAchievementSchema:
// 原表按整数 account_id 建键,Go 的角色表用 TEXT account 列,这里统一改成 TEXT account。
const achievementCNSchema = `CREATE TABLE IF NOT EXISTS account_achievement_progress_cn(
 account TEXT NOT NULL,
 achievement_id INTEGER NOT NULL,
 progress INTEGER NOT NULL DEFAULT 0 CHECK(progress >= 0),
 maximum INTEGER NOT NULL DEFAULT 0 CHECK(maximum >= 0),
 PRIMARY KEY(account, achievement_id));
CREATE TABLE IF NOT EXISTS account_achievement_claims_cn(
 account TEXT NOT NULL,
 kind INTEGER NOT NULL,
 object_id INTEGER NOT NULL,
 points INTEGER NOT NULL DEFAULT 0,
 category INTEGER NOT NULL DEFAULT 0,
 character_id INTEGER NOT NULL DEFAULT 0,
 claimed_at INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(account, kind, object_id));
CREATE TABLE IF NOT EXISTS account_achievement_settings_cn(
 account TEXT PRIMARY KEY,
 reputation INTEGER NOT NULL DEFAULT -1);`

// AchievementCategoryCN 是 N2168 快照的分类汇总行。
type AchievementCategoryCN struct {
	ID int
	X  int
	Y  int
}

// AchievementEntryCN 是 N2168 快照的成就条目行。
type AchievementEntryCN struct {
	ID       int
	Stage    int
	Progress int
	D        int
	E        int
}

// AchievementSnapshotCN 是一次 Snapshot 的结果,对应 C# BuildNotice 的入参。
type AchievementSnapshotCN struct {
	Categories []AchievementCategoryCN
	Entries    []AchievementEntryCN
	Total      int
	Reputation int
	Percent    float32
}

// ValidAchievementReputationCN 对应 C# Cn115Achievements.ValidReputation:
// -1 为清除标记,其余为 CN reputation.cos 允许的铭牌编号。
func ValidAchievementReputationCN(v int) bool {
	if v == -1 || (v >= 2 && v <= 8) || v == 10 || v == 11 || (v >= 13 && v <= 15) || v == 23 || v == 24 {
		return true
	}
	return v >= 27 && v <= 70
}

// AchievementSnapshotCN 镜像 Cn115Achievements.Snapshot(account, character, kind, id, reputation):
//
//	kind=0 只查询并返回快照;
//	kind=1 领取一个分类(id 1..5 会规范成 100..500)里所有达成的成就;
//	kind=2 领取单个成就(id 必须在目录内);
//	reputation!=nil 时先写入账号铭牌设置,否则快照使用已保存值(非法时回退 -1)。
//
// 返回 (nil, nil) 表示 C# 会返回 null 的请求(参数非法或角色不属于该账号)。
func (s *Store) AchievementSnapshotCN(ctx context.Context, account string, roleID int64, kind, id int, reputation *int) (*AchievementSnapshotCN, error) {
	if kind < 0 || kind > 2 {
		return nil, nil
	}
	if kind == 2 {
		if _, ok := catalog.Achievement115ByID(id); !ok {
			return nil, nil
		}
	}
	if reputation != nil && !ValidAchievementReputationCN(*reputation) {
		return nil, nil
	}
	if kind == 1 {
		if id >= 1 && id <= 5 {
			id *= 100
		}
		if id != 100 && id != 200 && id != 300 && id != 400 && id != 500 {
			return nil, nil
		}
	}
	if _, e := s.db.ExecContext(ctx, achievementCNSchema); e != nil {
		return nil, e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()

	// 角色必须属于该账号(C#: SELECT 1 FROM character WHERE account_id=$a AND character_id=$ch)。
	var one int
	if e = tx.QueryRowContext(ctx, `SELECT 1 FROM characters WHERE account=? AND id=?`, account, roleID).Scan(&one); e == sql.ErrNoRows {
		return nil, nil
	} else if e != nil {
		return nil, e
	}

	// 职业等级进度:职业 0..17 映射到 1101003..1101020(16/17 特判),最大 115。
	if _, e = tx.ExecContext(ctx, `INSERT INTO account_achievement_progress_cn(account,achievement_id,progress,maximum)
 SELECT ?,CASE profession WHEN 16 THEN 1101035 WHEN 17 THEN 1101037 ELSE 1101003+profession END,MAX(level),115
 FROM characters WHERE account=? AND profession BETWEEN 0 AND 17 GROUP BY profession
 ON CONFLICT(account,achievement_id) DO UPDATE SET
  progress=MAX(progress,excluded.progress),maximum=MAX(maximum,excluded.maximum)
  WHERE progress<excluded.progress OR maximum<excluded.maximum`, account, account); e != nil {
		return nil, e
	}
	if reputation != nil {
		if _, e = tx.ExecContext(ctx, `INSERT INTO account_achievement_settings_cn(account,reputation) VALUES(?,?)
 ON CONFLICT(account) DO UPDATE SET reputation=excluded.reputation`, account, *reputation); e != nil {
			return nil, e
		}
	}

	progress := map[int]int{}
	rows, e := tx.QueryContext(ctx, `SELECT achievement_id,MIN(MAX(progress,0),2147483647) FROM account_achievement_progress_cn WHERE account=?`, account)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var id, value int
		if e = rows.Scan(&id, &value); e != nil {
			rows.Close()
			return nil, e
		}
		progress[id] = value
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return nil, e
	}
	rows.Close()

	if kind != 0 {
		now := time.Now().Unix()
		for _, def := range catalog.Achievement115Entries() {
			if (kind == 1 && def.Category != id) || (kind == 2 && def.ID != id) {
				continue
			}
			if def.Threshold < 1 || progress[def.ID] < def.Threshold {
				continue
			}
			if _, e = tx.ExecContext(ctx, `INSERT INTO account_achievement_claims_cn(account,kind,object_id,points,category,character_id,claimed_at)
 VALUES (?,2,?,?,?,?,?) ON CONFLICT(account,kind,object_id) DO NOTHING`,
				account, def.ID, def.Points, def.Category, roleID, now); e != nil {
				return nil, e
			}
		}
	}

	// 已领取明细:未知 id 忽略、重复 id 只算一次、积分夹在 [0, def.Points]。
	done := map[int]bool{}
	totals := map[int]int{}
	claimRows, e := tx.QueryContext(ctx, `SELECT object_id,points FROM account_achievement_claims_cn WHERE account=? AND kind=2`, account)
	if e != nil {
		return nil, e
	}
	for claimRows.Next() {
		var objectID, points int
		if e = claimRows.Scan(&objectID, &points); e != nil {
			claimRows.Close()
			return nil, e
		}
		def, ok := catalog.Achievement115ByID(objectID)
		if !ok || done[def.ID] {
			continue
		}
		done[def.ID] = true
		if points < 0 {
			points = 0
		}
		if points > def.Points {
			points = def.Points
		}
		totals[def.Category] += points
	}
	if e = claimRows.Err(); e != nil {
		claimRows.Close()
		return nil, e
	}
	claimRows.Close()

	total := 0
	for _, v := range totals {
		total += v
	}
	categories := []AchievementCategoryCN{{ID: 1, X: 0, Y: total}}
	for cat := 100; cat <= 500; cat += 100 {
		categories = append(categories, AchievementCategoryCN{ID: cat, X: 0, Y: totals[cat]})
	}
	defs := catalog.Achievement115Entries()
	entries := make([]AchievementEntryCN, 0, len(defs))
	for _, def := range defs {
		stage := 1
		value := progress[def.ID]
		if done[def.ID] {
			stage = 2
			if value < def.Threshold {
				value = def.Threshold
			}
		}
		entries = append(entries, AchievementEntryCN{ID: def.ID, Stage: stage, Progress: value, D: 0, E: 0})
	}

	rep := -1
	var saved int
	if e = tx.QueryRowContext(ctx, `SELECT reputation FROM account_achievement_settings_cn WHERE account=?`, account).Scan(&saved); e == nil {
		if saved >= -1 && saved <= 70 && ValidAchievementReputationCN(saved) {
			rep = saved
		}
	} else if e != sql.ErrNoRows {
		return nil, e
	}

	percent := float32(0)
	if n := catalog.Achievement115Count(); n > 0 {
		percent = float32(len(done)) * 100 / float32(n)
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return &AchievementSnapshotCN{
		Categories: categories,
		Entries:    entries,
		Total:      total,
		Reputation: rep,
		Percent:    percent,
	}, nil
}

func (s *Store) AccountOf(ctx context.Context, role int64) (string, error) {
	var account string
	e := s.db.QueryRowContext(ctx, `SELECT account FROM characters WHERE id=?`, role).Scan(&account)
	if e == sql.ErrNoRows {
		return "", nil
	}
	return account, e
}
