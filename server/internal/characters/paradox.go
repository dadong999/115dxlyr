package characters

import (
	"context"
	"database/sql"
	"math/rand"
	"time"

	"dnflocal/internal/catalog"
)

// ---------------------------------------------------------------------------
// 悖论迷宫 (labyrinth of paradox) 账号级/角色级状态。
//
// 对应 C# Cn110ParadoxStoreR25 + Cn110ParadoxBattleStoreR26 的结构化字段:
//   region/preset          当前进入的区域与棋盘预设
//   day_key + 三种券        每日(按 UTC+6 点换日,与 C# utcOffset-6h 一致)补给
//   visible/cleared        35 位(5 区 × 7 格)揭示/通关掩码
//   bookmark               书签区域(-1 = 无)
//   relic[3]/pending_relic 三格已装备圣物与待选圣物
//   hunt_count/hunt_day    当日讨伐次数
// ---------------------------------------------------------------------------

// ParadoxInitialVisible 是棋盘初始已揭示的五格(每区中心格 3)。
const ParadoxInitialVisible = int64(1)<<3 | int64(1)<<10 | int64(1)<<17 | int64(1)<<24 | int64(1)<<31

// ParadoxState 是单个角色在悖论迷宫里的持久化状态。
type ParadoxState struct {
	Region           int
	Preset           int
	DayKey           string
	CenterTickets    int
	SideTickets      int
	DiscoveryTickets int
	Visible          int64
	Cleared          int64
	Bookmark         int
	Relic            [3]byte
	PendingRelic     byte
	HuntCount        int
	HuntDay          string
}

const paradoxSchema = `CREATE TABLE IF NOT EXISTS paradox_state(
 character_id INTEGER PRIMARY KEY,
 region INTEGER NOT NULL DEFAULT 0,
 preset INTEGER NOT NULL DEFAULT 0,
 day_key TEXT NOT NULL DEFAULT '',
 center_tickets INTEGER NOT NULL DEFAULT 0,
 side_tickets INTEGER NOT NULL DEFAULT 0,
 discovery_tickets INTEGER NOT NULL DEFAULT 0,
 visible INTEGER NOT NULL DEFAULT 0,
 cleared INTEGER NOT NULL DEFAULT 0,
 bookmark INTEGER NOT NULL DEFAULT -1,
 relic0 INTEGER NOT NULL DEFAULT 0,
 relic1 INTEGER NOT NULL DEFAULT 0,
 relic2 INTEGER NOT NULL DEFAULT 0,
 pending_relic INTEGER NOT NULL DEFAULT 0,
 hunt_count INTEGER NOT NULL DEFAULT 0,
 hunt_day TEXT NOT NULL DEFAULT '')`

// ParadoxDayKey 返回悖论迷宫的"当日"键:本地时区正午偏移再减 6 小时,
// 即每日 06:00 换日(对照 C# utcOffset - 6h 的 yyyy-MM-dd)。
func ParadoxDayKey(now time.Time) string {
	local := now.In(time.FixedZone("UTC+8", 8*3600)).Add(-6 * time.Hour)
	return local.Format("2006-01-02")
}

func (s *Store) openParadoxSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, paradoxSchema)
	return err
}

// ParadoxState 读取角色状态;首次访问建初始棋盘,跨日补券并落盘。
func (s *Store) ParadoxState(ctx context.Context, role int64, now time.Time) (ParadoxState, error) {
	var st ParadoxState
	if role <= 0 {
		return st, sql.ErrNoRows
	}
	if err := s.openParadoxSchema(ctx); err != nil {
		return st, err
	}
	day := ParadoxDayKey(now)
	var relic0, relic1, relic2 int
	err := s.db.QueryRowContext(ctx, `SELECT region,preset,day_key,center_tickets,side_tickets,discovery_tickets,
		visible,cleared,bookmark,relic0,relic1,relic2,pending_relic,hunt_count,hunt_day
		FROM paradox_state WHERE character_id=?`, role).
		Scan(&st.Region, &st.Preset, &st.DayKey, &st.CenterTickets, &st.SideTickets, &st.DiscoveryTickets,
			&st.Visible, &st.Cleared, &st.Bookmark, &relic0, &relic1, &relic2, &st.PendingRelic, &st.HuntCount, &st.HuntDay)
	if err == sql.ErrNoRows {
		st = ParadoxState{
			Region: 0, Preset: rand.Intn(catalog.ParadoxPresets),
			DayKey: day, CenterTickets: catalog.ParadoxMainTickets,
			SideTickets: catalog.ParadoxSideTickets, DiscoveryTickets: catalog.ParadoxDiscoveryTickets,
			Visible: ParadoxInitialVisible, Cleared: 0, Bookmark: -1, HuntDay: day,
		}
		if err = s.ParadoxSave(ctx, role, st); err != nil {
			return st, err
		}
		return st, nil
	}
	if err != nil {
		return st, err
	}
	st.Relic = [3]byte{byte(relic0), byte(relic1), byte(relic2)}
	changed := false
	// 跨日:补满三种券(与 C# 的 Console 日切 +筹码一致,不清空已有余额)。
	if st.DayKey < day {
		st.DayKey = day
		st.CenterTickets += catalog.ParadoxMainTickets
		st.SideTickets += catalog.ParadoxSideTickets
		st.DiscoveryTickets += catalog.ParadoxDiscoveryTickets
		changed = true
	}
	if st.HuntDay < day {
		// 跨日重置当日讨伐次数(C# 按每日重置窗口发讨伐回执,配额随日切归零)。
		st.HuntDay = day
		st.HuntCount = 0
		changed = true
	}
	if changed {
		if err = s.ParadoxSave(ctx, role, st); err != nil {
			return st, err
		}
	}
	return st, nil
}

// ParadoxSave 落盘角色状态。
func (s *Store) ParadoxSave(ctx context.Context, role int64, st ParadoxState) error {
	if err := s.openParadoxSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO paradox_state(character_id,region,preset,day_key,center_tickets,
		side_tickets,discovery_tickets,visible,cleared,bookmark,relic0,relic1,relic2,pending_relic,hunt_count,hunt_day)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(character_id) DO UPDATE SET region=excluded.region,preset=excluded.preset,day_key=excluded.day_key,
		center_tickets=excluded.center_tickets,side_tickets=excluded.side_tickets,discovery_tickets=excluded.discovery_tickets,
		visible=excluded.visible,cleared=excluded.cleared,bookmark=excluded.bookmark,relic0=excluded.relic0,relic1=excluded.relic1,
		relic2=excluded.relic2,pending_relic=excluded.pending_relic,hunt_count=excluded.hunt_count,hunt_day=excluded.hunt_day`,
		role, st.Region, st.Preset, st.DayKey, st.CenterTickets, st.SideTickets, st.DiscoveryTickets,
		st.Visible, st.Cleared, st.Bookmark, int(st.Relic[0]), int(st.Relic[1]), int(st.Relic[2]),
		int(st.PendingRelic), st.HuntCount, st.HuntDay)
	return err
}
