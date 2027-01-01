package characters

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"

	"dnflocal/internal/catalog"
)

// A season's lifetime total is the sum of its sources. Keep the weekly
// counters separately so a Thursday reset never erases earned experience.
const oathXP567Schema = `CREATE TABLE IF NOT EXISTS account_oath_xp567(
	account TEXT NOT NULL, season INTEGER NOT NULL, source INTEGER NOT NULL,
	total INTEGER NOT NULL CHECK(total>0), week INTEGER NOT NULL,
	uses INTEGER NOT NULL CHECK(uses>0), weekly INTEGER NOT NULL CHECK(weekly>0 AND weekly<=total),
	PRIMARY KEY(account,season,source))`

type OathWeek567 struct {
	Source, Kind, Count, XP uint32
	Client                  byte
}
type OathProgress567 struct {
	XP      uint32
	Claimed uint32
	Week    []OathWeek567
	History []SeasonOathRow567
}

type oathRows567 interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func oathProgress567(ctx context.Context, q oathRows567, week int64) (OathProgress567, error) {
	var state OathProgress567
	rows, err := q.QueryContext(ctx, `SELECT source,total,week,uses,weekly FROM account_oath_xp567
		WHERE account='local-stage1' AND season=1 ORDER BY source`)
	if err != nil {
		return state, err
	}
	defer rows.Close()
	for rows.Next() {
		var row OathWeek567
		var w int64
		var total uint32
		if err := rows.Scan(&row.Source, &total, &w, &row.Count, &row.XP); err != nil {
			return state, err
		}
		if total > ^uint32(0)-state.XP {
			return state, errors.New("invalid oath experience total")
		}
		state.XP += total
		if w == week {
			row.Kind = 6 // etc,与旧版经验道具行一致
			state.Week = append(state.Week, row)
		}
	}
	if err := rows.Err(); err != nil {
		return state, err
	}
	rows.Close()
	st, err := seasonLevelState567(ctx, q, 1)
	if err != nil {
		return state, err
	}
	if st.Experience > state.XP {
		state.XP = st.Experience
	}
	state.Claimed = st.ClaimedRewards
	weekRows, err := q.QueryContext(ctx, `SELECT source_id,source_type,client_source,count,experience FROM account_season_week WHERE account='local-stage1' AND season=1 AND week=? ORDER BY source_type,source_id,client_source`, week)
	if err != nil {
		return state, err
	}
	for weekRows.Next() {
		var row OathWeek567
		var kind, client uint32
		if err := weekRows.Scan(&row.Source, &kind, &client, &row.Count, &row.XP); err != nil {
			weekRows.Close()
			return state, err
		}
		row.Kind, row.Client = kind, byte(client)
		state.Week = append(state.Week, row)
	}
	if err := weekRows.Err(); err != nil {
		weekRows.Close()
		return state, err
	}
	weekRows.Close()
	sort.SliceStable(state.Week, func(i, j int) bool {
		a, b := state.Week[i], state.Week[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.Client < b.Client
	})
	hist, err := q.QueryContext(ctx, `SELECT item_id,created_at,character_name FROM account_season_oath WHERE account='local-stage1' AND season=1 ORDER BY ordinal LIMIT 1000`)
	if err != nil {
		return state, err
	}
	defer hist.Close()
	for hist.Next() {
		var row SeasonOathRow567
		if err := hist.Scan(&row.ItemID, &row.CreatedAt, &row.CharacterName); err != nil {
			return state, err
		}
		state.History = append(state.History, row)
	}
	return state, hist.Err()
}

func (s *Store) OathProgress567(ctx context.Context, now time.Time) (OathProgress567, error) {
	if err := s.ensureSeason567(ctx); err != nil {
		return OathProgress567{}, err
	}
	return oathProgress567(ctx, s.db, romeo567Week(now))
}

// Credit and consumption share one transaction. A moved item, an unsupported
// script or an already capped account must never spend a use.
func (s *Store) UseOathXP567(ctx context.Context, role int64, slot uint16, item catalog.Item, season catalog.OathSeason567, now time.Time) (OathProgress567, Item, error) {
	var zero OathProgress567
	if err := s.ensureSeason567(ctx); err != nil {
		return zero, Item{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return zero, Item{}, err
	}
	defer tx.Rollback()
	var level byte
	if err = tx.QueryRowContext(ctx, `SELECT level FROM characters WHERE id=? AND account='local-stage1'`, role).Scan(&level); err != nil {
		return zero, Item{}, err
	}
	if season.InitialLevel(level) == 0 {
		return zero, Item{}, errors.New("请达到115级后再使用迷雾誓约经验道具。")
	}
	source, gain := season.ItemExperience(item, level)
	if gain == 0 || source == 0 {
		return zero, Item{}, errors.New("该道具不支持增加迷雾誓约经验。")
	}
	week := romeo567Week(now)
	current, err := oathProgress567(ctx, tx, week)
	if err != nil {
		return zero, Item{}, err
	}
	limit := season.MaximumXP()
	if current.XP >= limit {
		return zero, Item{}, errors.New("迷雾誓约已满级，道具已保留。")
	}
	gain = min(gain, limit-current.XP)
	left, err := consumeMedicine(ctx, tx, role, slot, item.ID)
	if err != nil {
		return zero, Item{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO account_oath_xp567(account,season,source,total,week,uses,weekly)
	VALUES('local-stage1',1,?,?,?,1,?) ON CONFLICT(account,season,source) DO UPDATE SET
	total=total+excluded.total,week=excluded.week,
	uses=CASE WHEN week=excluded.week THEN uses+1 ELSE 1 END,
	weekly=CASE WHEN week=excluded.week THEN weekly+excluded.weekly ELSE excluded.weekly END`, source, gain, week, gain)
	if err != nil {
		return zero, Item{}, err
	}
	if err = syncSeasonXP567(ctx, tx, current.XP+gain); err != nil {
		return zero, Item{}, err
	}
	next, err := oathProgress567(ctx, tx, week)
	if err != nil {
		return zero, Item{}, err
	}
	if next.XP != current.XP+gain {
		return zero, Item{}, errors.New("迷雾誓约经验保存失败，道具已保留。")
	}
	if err = tx.Commit(); err != nil {
		return zero, Item{}, err
	}
	return next, left, nil
}
