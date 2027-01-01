package characters

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"

	"dnflocal/internal/catalog"
)

// 56.7.15 迷雾誓约(赛季等级)的账号级持久化扩展:阶段奖励领取位图、太初誓约
// 获取次数与获取历史。基础经验/每周来源仍由 account_oath_xp567 维护,这里通过
// ensureSeasonSchema 同步到 account_season_level.experience,与 C# Cn115Season /
// SqliteSeasonStore 的字段和校验保持一致。
const seasonSchema567 = `
CREATE TABLE IF NOT EXISTS account_oath_xp567(
	account TEXT NOT NULL, season INTEGER NOT NULL, source INTEGER NOT NULL,
	total INTEGER NOT NULL CHECK(total>0), week INTEGER NOT NULL,
	uses INTEGER NOT NULL CHECK(uses>0), weekly INTEGER NOT NULL CHECK(weekly>0 AND weekly<=total),
	PRIMARY KEY(account,season,source));
CREATE TABLE IF NOT EXISTS account_season_level(
	account TEXT NOT NULL, season INTEGER NOT NULL,
	experience INTEGER NOT NULL DEFAULT 0, claimed_rewards INTEGER NOT NULL DEFAULT 0,
	acquisitions INTEGER NOT NULL DEFAULT 0, revision INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(account,season));
CREATE TABLE IF NOT EXISTS account_season_oath(
	account TEXT NOT NULL, season INTEGER NOT NULL, ordinal INTEGER NOT NULL,
	item_id INTEGER NOT NULL, created_at INTEGER NOT NULL, character_name BLOB NOT NULL,
	PRIMARY KEY(account,season,ordinal));
CREATE TABLE IF NOT EXISTS account_season_week(
	account TEXT NOT NULL, season INTEGER NOT NULL, week INTEGER NOT NULL,
	source_id INTEGER NOT NULL, source_type INTEGER NOT NULL CHECK(source_type BETWEEN 1 AND 6),
	client_source INTEGER NOT NULL DEFAULT 0, count INTEGER NOT NULL DEFAULT 0,
	experience INTEGER NOT NULL DEFAULT 0, bonus_experience INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(account,season,week,source_id,source_type,client_source));
CREATE TABLE IF NOT EXISTS account_season_credit(
	account TEXT NOT NULL, season INTEGER NOT NULL, event_key TEXT NOT NULL,
	character_id INTEGER NOT NULL, source_id INTEGER NOT NULL, source_type INTEGER NOT NULL CHECK(source_type BETWEEN 1 AND 6),
	client_source INTEGER NOT NULL DEFAULT 0, difficulty INTEGER NOT NULL DEFAULT 0,
	count INTEGER NOT NULL DEFAULT 0, bonus_percent INTEGER NOT NULL DEFAULT 0,
	require_full INTEGER NOT NULL DEFAULT 0, week INTEGER NOT NULL,
	experience INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(account,season,event_key));`

type SeasonLevelState567 struct {
	Experience     uint32
	ClaimedRewards uint32
	Acquisitions   uint32
	Revision       uint32
}

type SeasonOathRow567 struct {
	ItemID        uint32
	CreatedAt     uint32
	CharacterName []byte
}

type seasonExec567 interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func execSeasonSchema567(ctx context.Context, q seasonExec567) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS account_oath_xp567(account TEXT NOT NULL, season INTEGER NOT NULL, source INTEGER NOT NULL, total INTEGER NOT NULL CHECK(total>0), week INTEGER NOT NULL, uses INTEGER NOT NULL CHECK(uses>0), weekly INTEGER NOT NULL CHECK(weekly>0 AND weekly<=total), PRIMARY KEY(account,season,source))`,
		`CREATE TABLE IF NOT EXISTS account_season_level(account TEXT NOT NULL, season INTEGER NOT NULL, experience INTEGER NOT NULL DEFAULT 0, claimed_rewards INTEGER NOT NULL DEFAULT 0, acquisitions INTEGER NOT NULL DEFAULT 0, revision INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(account,season))`,
		`CREATE TABLE IF NOT EXISTS account_season_oath(account TEXT NOT NULL, season INTEGER NOT NULL, ordinal INTEGER NOT NULL, item_id INTEGER NOT NULL, created_at INTEGER NOT NULL, character_name BLOB NOT NULL, PRIMARY KEY(account,season,ordinal))`,
		`CREATE TABLE IF NOT EXISTS account_season_week(account TEXT NOT NULL, season INTEGER NOT NULL, week INTEGER NOT NULL, source_id INTEGER NOT NULL, source_type INTEGER NOT NULL CHECK(source_type BETWEEN 1 AND 6), client_source INTEGER NOT NULL DEFAULT 0, count INTEGER NOT NULL DEFAULT 0, experience INTEGER NOT NULL DEFAULT 0, bonus_experience INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(account,season,week,source_id,source_type,client_source))`,
		`CREATE TABLE IF NOT EXISTS account_season_credit(account TEXT NOT NULL, season INTEGER NOT NULL, event_key TEXT NOT NULL, character_id INTEGER NOT NULL, source_id INTEGER NOT NULL, source_type INTEGER NOT NULL CHECK(source_type BETWEEN 1 AND 6), client_source INTEGER NOT NULL DEFAULT 0, difficulty INTEGER NOT NULL DEFAULT 0, count INTEGER NOT NULL DEFAULT 0, bonus_percent INTEGER NOT NULL DEFAULT 0, require_full INTEGER NOT NULL DEFAULT 0, week INTEGER NOT NULL, experience INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(account,season,event_key))`,
	} {
		if _, err := q.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ensureSeason567(ctx context.Context) error {
	return execSeasonSchema567(ctx, s.db)
}

// seasonLevelState567 读取并同步账号赛季状态。旧存档只有 account_oath_xp567,
// 首次读取时用其 total 之和初始化 account_season_level.experience。
func seasonLevelState567(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, season uint32) (SeasonLevelState567, error) {
	var st SeasonLevelState567
	var exp, claimed, acq, rev int64
	err := q.QueryRowContext(ctx, `SELECT experience,claimed_rewards,acquisitions,revision FROM account_season_level WHERE account='local-stage1' AND season=?`, season).Scan(&exp, &claimed, &acq, &rev)
	if err == sql.ErrNoRows {
		exp = 0
	} else if err != nil {
		return st, err
	}
	var legacy int64
	if err = q.QueryRowContext(ctx, `SELECT COALESCE(SUM(total),0) FROM account_oath_xp567 WHERE account='local-stage1' AND season=?`, season).Scan(&legacy); err != nil {
		return st, err
	}
	if legacy > exp {
		exp = legacy
	}
	st = SeasonLevelState567{Experience: uint32(exp), ClaimedRewards: uint32(claimed), Acquisitions: uint32(acq), Revision: uint32(rev)}
	return st, nil
}

func seasonUpsertLevelTx(ctx context.Context, tx *sql.Tx, season uint32, st SeasonLevelState567) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO account_season_level(account,season,experience,claimed_rewards,acquisitions,revision) VALUES('local-stage1',?,?,?,?,?)
ON CONFLICT(account,season) DO UPDATE SET experience=excluded.experience,claimed_rewards=excluded.claimed_rewards,acquisitions=excluded.acquisitions,revision=excluded.revision`,
		season, st.Experience, st.ClaimedRewards, st.Acquisitions, st.Revision)
	return err
}

func (s *Store) SeasonState567(ctx context.Context) (SeasonLevelState567, error) {
	if err := s.ensureSeason567(ctx); err != nil {
		return SeasonLevelState567{}, err
	}
	return seasonLevelState567(ctx, s.db, 1)
}

func (s *Store) SeasonOathHistory567(ctx context.Context) ([]SeasonOathRow567, error) {
	if err := s.ensureSeason567(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT item_id,created_at,character_name FROM account_season_oath WHERE account='local-stage1' AND season=1 ORDER BY ordinal LIMIT 1000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SeasonOathRow567
	for rows.Next() {
		var row SeasonOathRow567
		if err = rows.Scan(&row.ItemID, &row.CreatedAt, &row.CharacterName); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// syncSeasonXP567 把道具经验带来的新总经验写入 account_season_level(只增不减)。
func syncSeasonXP567(ctx context.Context, tx *sql.Tx, xp uint32) error {
	st, err := seasonLevelState567(ctx, tx, 1)
	if err != nil {
		return err
	}
	if xp > st.Experience {
		st.Experience = xp
		return seasonUpsertLevelTx(ctx, tx, 1, st)
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO account_season_level(account,season,experience) VALUES('local-stage1',1,?)`, st.Experience); err != nil {
		return err
	}
	return nil
}

// SeasonClaimStage 领取迷雾誓约阶段奖励(C2S 2416)。奖励物品按堆叠规则直接
// 放进角色背包;与领取位图在同一事务里提交,失败不产生任何变化。
// status: applied / claimed / level / inventory / invalid。
func (s *Store) SeasonClaimStage(ctx context.Context, role int64, season catalog.OathSeason567, reward catalog.OathSeasonReward, kind string, stackLimit uint32) (string, error) {
	slotMin, slotMax, ok := catalog.StackableSlotRange(kind)
	if !ok || reward.Item == 0 || reward.Count == 0 {
		return "invalid", nil
	}
	if err := s.ensureSeason567(ctx); err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var owned int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM characters WHERE id=? AND account='local-stage1'`, role).Scan(&owned); err != nil {
		return "", err
	}
	if owned != 1 {
		return "invalid", nil
	}
	st, err := seasonLevelState567(ctx, tx, 1)
	if err != nil {
		return "", err
	}
	if st.ClaimedRewards&reward.BitMask != 0 {
		return "claimed", nil
	}
	if season.SeasonLevel(st.Experience) < reward.Stage {
		return "level", nil
	}
	used, err := usedBagSlots(ctx, tx, role)
	if err != nil {
		return "", err
	}
	if _, err = placeStackable(ctx, tx, role, reward.Item, reward.Count, stackLimit, slotMin, slotMax, used); err != nil {
		return "inventory", err
	}
	next := st
	next.ClaimedRewards |= reward.BitMask
	next.Revision++
	if err = seasonUpsertLevelTx(ctx, tx, 1, next); err != nil {
		return "", err
	}
	return "applied", tx.Commit()
}

// AddSeasonWeek567 记录一次每周迷雾誓约经验来源(副本/军团/攻坚战通关或经验
// 道具),语义对照 C# SqliteSeasonStore.AddWeekExperience:eventKey 幂等,
// 首次先写 account_season_credit 再累加 account_season_week 并推进账号总经验与
// revision。重复 eventKey 返回 applied=false 且不改变任何数据。
func (s *Store) AddSeasonWeek567(ctx context.Context, season uint32, now time.Time, role int64, sourceID, sourceType uint32, difficulty byte, count, experience, bonusExperience, bonusPercent uint32, eventKey string) (SeasonLevelState567, bool, error) {
	var zero SeasonLevelState567
	if season == 0 || role <= 0 || sourceType < 1 || sourceType > 6 || eventKey == "" || count == 0 || experience == 0 && bonusExperience == 0 {
		return zero, false, fmt.Errorf("invalid season week credit")
	}
	if err := s.ensureSeason567(ctx); err != nil {
		return zero, false, err
	}
	week := romeo567Week(now)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return zero, false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO account_season_credit(account,season,event_key,character_id,source_id,source_type,client_source,difficulty,count,bonus_percent,require_full,week,experience) VALUES('local-stage1',?,?,?,?,?,0,?,?,?,0,?,?)`,
		season, eventKey, role, sourceID, sourceType, difficulty, count, bonusPercent, week, experience)
	if err != nil {
		return zero, false, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return zero, false, nil
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO account_season_level(account,season) VALUES('local-stage1',?)`, season); err != nil {
		return zero, false, err
	}
	st, err := seasonLevelState567(ctx, tx, season)
	if err != nil {
		return zero, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO account_season_week(account,season,week,source_id,source_type,client_source,count,experience,bonus_experience) VALUES('local-stage1',?,?,?,?,0,?,?,?)
ON CONFLICT(account,season,week,source_id,source_type,client_source) DO UPDATE SET count=count+excluded.count, experience=experience+excluded.experience, bonus_experience=bonus_experience+excluded.bonus_experience`,
		season, week, sourceID, sourceType, count, experience, bonusExperience); err != nil {
		return zero, false, err
	}
	total := uint64(experience) + uint64(bonusExperience)
	newExp := uint64(st.Experience) + total
	if newExp > math.MaxUint32 {
		return zero, false, fmt.Errorf("season experience overflow")
	}
	st.Experience = uint32(newExp)
	st.Revision++
	if err = seasonUpsertLevelTx(ctx, tx, season, st); err != nil {
		return zero, false, err
	}
	if err = tx.Commit(); err != nil {
		return zero, false, err
	}
	return st, true, nil
}

// SeasonAcquireOath 获取一次太初誓约(C2S 2405):需有可获取次数、角色未持有该
// 誓约且背包有空位;装备与次数/历史记录同事务提交。status: applied / invalid /
// limit / owned / inventory。
func (s *Store) SeasonAcquireOath(ctx context.Context, role int64, season catalog.OathSeason567, item uint32, durability uint16, characterName []byte, nowUnix int64) (string, error) {
	if item == 0 || len(characterName) == 0 {
		return "invalid", nil
	}
	if err := s.ensureSeason567(ctx); err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var owned int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM characters WHERE id=? AND account='local-stage1'`, role).Scan(&owned); err != nil {
		return "", err
	}
	if owned != 1 {
		return "invalid", nil
	}
	st, err := seasonLevelState567(ctx, tx, 1)
	if err != nil {
		return "", err
	}
	if st.Acquisitions >= season.MaxOathAcquisitions() || season.AcquisitionCount(st.Experience) <= st.Acquisitions {
		return "limit", nil
	}
	var has int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM items WHERE character_id=? AND template=?`, role, item).Scan(&has); err != nil {
		return "", err
	}
	if has != 0 {
		return "owned", nil
	}
	used, err := usedBagSlots(ctx, tx, role)
	if err != nil {
		return "", err
	}
	ordinal := st.Acquisitions + 1
	origin := fmt.Sprintf("season-oath:1:%d", ordinal)
	if _, err = placeEquipment(ctx, tx, role, item, durability, origin, used); err != nil {
		return "inventory", err
	}
	next := st
	next.Acquisitions = ordinal
	next.Revision++
	if err = seasonUpsertLevelTx(ctx, tx, 1, next); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO account_season_oath(account,season,ordinal,item_id,created_at,character_name) VALUES('local-stage1',1,?,?,?,?)`, ordinal, item, nowUnix, characterName); err != nil {
		return "", err
	}
	return "applied", tx.Commit()
}
