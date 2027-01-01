package characters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"dnflocal/internal/catalog"
)

// PassEventState567 is the persisted ordinary battle-pass progress for one
// account (event 2763). Field names intentionally mirror the CN reference.
type PassEventState567 struct {
	Tier       int              `json:"tier"`
	Exp        int64            `json:"exp"`
	Day        int              `json:"day"`
	Daily      map[string]int64 `json:"daily"`
	DailyDone  map[string]bool  `json:"dailyDone"`
	Week       int              `json:"week"`
	Repeat     map[string]int64 `json:"repeat"`
	WeekExp    int64            `json:"weekExp"`
	LoginDay   int              `json:"loginDay"`
	FatigueDay int64            `json:"fatigueDay"`
	FatigueUse uint32           `json:"fatigueUsed"`
	Free       uint64           `json:"free"`
	Paid       uint64           `json:"paid"`
	initial    bool
}

type PassEventRow567 struct {
	Mission   uint16
	Progress  uint32
	Completed bool
}

type PassEventView567 struct {
	Tier                  int
	Level                 int
	InLevelExp            int64
	TotalExp              int64
	Daily, Repeat         []PassEventRow567
	WeekExp, Cap          int64
	Free, Paid            uint64
	UnclaimedFree, Unpaid []int
}

type PassEventReward567 struct {
	Template, Count uint32
	Kind            string
	StackLimit      uint32
}

var ErrPassEventClaim567 = errors.New("通行券等级未达到要求或尚未开启尊享")

func (s *Store) openPassEvent567(ctx context.Context) error {
	if err := s.OpenMail(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS pass_event_567(
		account TEXT NOT NULL, event INTEGER NOT NULL, role INTEGER NOT NULL,
		state TEXT NOT NULL, PRIMARY KEY(account,event))`)
	return err
}

func (s *Store) passEventAccount(ctx context.Context, role int64) (string, string, error) {
	var account, name string
	err := s.db.QueryRowContext(ctx, "SELECT account,name FROM characters WHERE id=?", role).Scan(&account, &name)
	return account, name, err
}

func passEventInit(st *PassEventState567) {
	if st.Daily == nil {
		st.Daily = map[string]int64{}
	}
	if st.DailyDone == nil {
		st.DailyDone = map[string]bool{}
	}
	if st.Repeat == nil {
		st.Repeat = map[string]int64{}
	}
}

func passEventRoll(st *PassEventState567, pass *catalog.PassEvent567, now time.Time) {
	day := pass.EffectiveDay(now)
	week := -1
	if day >= 0 {
		week = day / 7
	}
	if st.Day != day {
		st.Day = day
		st.Daily = map[string]int64{}
		st.DailyDone = map[string]bool{}
	}
	if st.Week != week {
		st.Week = week
		st.Repeat = map[string]int64{}
		st.WeekExp = 0
	}
	passEventInit(st)
}

func passEventGrant(st *PassEventState567, pass *catalog.PassEvent567, amount int64) int64 {
	if amount <= 0 {
		return 0
	}
	maxExp := pass.MaximumExp()
	cap := pass.CapFor(max(st.Week, 0))
	room := cap - st.Exp
	if maxExp-st.Exp < room {
		room = maxExp - st.Exp
	}
	if room < 0 {
		room = 0
	}
	if amount > room {
		amount = room
	}
	st.Exp += amount
	st.WeekExp += amount
	return amount
}

func (p *PassEventState567) view(pass *catalog.PassEvent567) PassEventView567 {
	level, inLevel := pass.LevelOf(p.Exp)
	v := PassEventView567{
		Tier: p.Tier, Level: level, InLevelExp: inLevel, TotalExp: p.Exp,
		WeekExp: p.WeekExp, Cap: pass.CapFor(max(p.Week, 0)),
		Free: p.Free, Paid: p.Paid,
	}
	for _, id := range pass.DailyFor(p.Day) {
		key := fmt.Sprint(id)
		cnt := p.Daily[key]
		m := pass.Mission(id)
		if m == nil {
			continue
		}
		if cnt > int64(m.Goal) {
			cnt = int64(m.Goal)
		}
		v.Daily = append(v.Daily, PassEventRow567{Mission: uint16(id), Progress: uint32(cnt), Completed: p.DailyDone[key] || cnt >= int64(m.Goal)})
	}
	for _, id := range pass.RepeatFor(p.Week) {
		key := fmt.Sprint(id)
		cnt := p.Repeat[key]
		if cnt > 0xffffffff {
			cnt = 0xffffffff
		}
		v.Repeat = append(v.Repeat, PassEventRow567{Mission: uint16(id), Progress: uint32(cnt)})
	}
	for lv := 1; lv <= level; lv++ {
		bit := uint64(1) << uint(lv-1)
		if _, ok := pass.RewardFor(lv, 0); ok && p.Free&bit == 0 {
			v.UnclaimedFree = append(v.UnclaimedFree, lv)
		}
		if _, ok := pass.RewardFor(lv, 1); ok && p.Tier == 1 && p.Paid&bit == 0 {
			v.Unpaid = append(v.Unpaid, lv)
		}
	}
	sort.Ints(v.UnclaimedFree)
	sort.Ints(v.Unpaid)
	return v
}

func (s *Store) passEventAdvance(st *PassEventState567, pass *catalog.PassEvent567, typ int, amount int64) {
	if amount <= 0 {
		return
	}
	for _, id := range pass.DailyFor(st.Day) {
		m := pass.Mission(id)
		if m == nil || m.Type != typ {
			continue
		}
		key := fmt.Sprint(id)
		if st.DailyDone[key] {
			continue
		}
		st.Daily[key] += amount
		if st.Daily[key] >= int64(m.Goal) {
			st.Daily[key] = int64(m.Goal)
			st.DailyDone[key] = true
			passEventGrant(st, pass, int64(m.Exp))
		}
	}
	for _, id := range pass.RepeatFor(st.Week) {
		m := pass.Mission(id)
		if m == nil || m.Type != typ {
			continue
		}
		key := fmt.Sprint(id)
		st.Repeat[key] += amount
		for st.Repeat[key] >= int64(m.Goal) {
			st.Repeat[key] -= int64(m.Goal)
			passEventGrant(st, pass, int64(m.Exp))
		}
	}
}

// PassEventTown567 rolls the schedule, credits the daily login/fatigue
// missions and returns the current projection.
func (s *Store) PassEventTown567(ctx context.Context, role int64, pass *catalog.PassEvent567, fatigueUsed16 uint16, now time.Time) (PassEventView567, error) {
	fatigueUsed := uint32(fatigueUsed16)
	var out PassEventView567
	if pass == nil || role <= 0 {
		return out, fmt.Errorf("pass event unavailable")
	}
	if err := s.openPassEvent567(ctx); err != nil {
		return out, err
	}
	account, _, err := s.passEventAccount(ctx, role)
	if err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, `INSERT INTO pass_event_567(account,event,role,state) VALUES(?,?,?,'{"day":-1,"week":-1,"loginDay":-1}')
		ON CONFLICT(account,event) DO UPDATE SET state=state RETURNING state`, account, pass.Event, role).Scan(&raw)
	if err != nil {
		return out, err
	}
	st := &PassEventState567{}
	if err = json.Unmarshal([]byte(raw), st); err != nil {
		st = &PassEventState567{}
	}
	st.initial = true
	passEventRoll(st, pass, now)
	if st.Day >= 0 && st.LoginDay != st.Day {
		st.LoginDay = st.Day
		s.passEventAdvance(st, pass, 30, 1)
	}
	if fatigueUsed < st.FatigueUse {
		st.FatigueUse = 0
	}
	if delta := int64(fatigueUsed - st.FatigueUse); delta > 0 {
		st.FatigueUse = fatigueUsed
		s.passEventAdvance(st, pass, 3, delta)
	}
	data, _ := json.Marshal(st)
	if _, err = tx.ExecContext(ctx, `UPDATE pass_event_567 SET state=?,role=? WHERE account=? AND event=?`, string(data), role, account, pass.Event); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	return st.view(pass), nil
}

// ActivatePassEvent567 marks the paid tier purchased (certificate item use).
func (s *Store) ActivatePassEvent567(ctx context.Context, role int64, pass *catalog.PassEvent567, now time.Time) (PassEventView567, bool, error) {
	var out PassEventView567
	if pass == nil || role <= 0 {
		return out, false, fmt.Errorf("pass event unavailable")
	}
	if err := s.openPassEvent567(ctx); err != nil {
		return out, false, err
	}
	account, _, err := s.passEventAccount(ctx, role)
	if err != nil {
		return out, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, `INSERT INTO pass_event_567(account,event,role,state) VALUES(?,?,?,'{"day":-1,"week":-1,"loginDay":-1}')
		ON CONFLICT(account,event) DO UPDATE SET state=state RETURNING state`, account, pass.Event, role).Scan(&raw)
	if err != nil {
		return out, false, err
	}
	st := &PassEventState567{}
	if json.Unmarshal([]byte(raw), st) != nil {
		st = &PassEventState567{}
	}
	changed := st.Tier != 1
	st.Tier = 1
	data, _ := json.Marshal(st)
	if _, err = tx.ExecContext(ctx, `UPDATE pass_event_567 SET state=?,role=? WHERE account=? AND event=?`, string(data), role, account, pass.Event); err != nil {
		return out, false, err
	}
	if err = tx.Commit(); err != nil {
		return out, false, err
	}
	passEventRoll(st, pass, now)
	return st.view(pass), changed, nil
}

// ClaimPassEvent567 claims free/paid level rewards and delivers them to mail.
func (s *Store) ClaimPassEvent567(ctx context.Context, role int64, pass *catalog.PassEvent567, tier int, all bool, level int, now time.Time,
	resolve func(uint32, uint32) (PassEventReward567, bool)) (bool, PassEventView567, error) {
	var view PassEventView567
	if pass == nil || role <= 0 || (tier != 0 && tier != 1) || level < 1 {
		return false, view, fmt.Errorf("invalid pass event claim")
	}
	if err := s.openPassEvent567(ctx); err != nil {
		return false, view, err
	}
	account, _, err := s.passEventAccount(ctx, role)
	if err != nil {
		return false, view, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, view, err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, `INSERT INTO pass_event_567(account,event,role,state) VALUES(?,?,?,'{"day":-1,"week":-1,"loginDay":-1}')
		ON CONFLICT(account,event) DO UPDATE SET state=state RETURNING state`, account, pass.Event, role).Scan(&raw)
	if err != nil {
		return false, view, err
	}
	st := &PassEventState567{}
	if json.Unmarshal([]byte(raw), st) != nil {
		st = &PassEventState567{}
	}
	passEventRoll(st, pass, now)
	if tier == 1 && st.Tier != 1 {
		return false, st.view(pass), ErrPassEventClaim567
	}
	currentLevel, _ := pass.LevelOf(st.Exp)
	if level > currentLevel {
		return false, st.view(pass), ErrPassEventClaim567
	}
	targets := []int{level}
	if all {
		targets = targets[:0]
		for lv := 1; lv <= level; lv++ {
			targets = append(targets, lv)
		}
	}
	mask := &st.Free
	if tier == 1 {
		mask = &st.Paid
	}
	var gifts []attendanceItem
	title := pass.FreeMailTitle
	if tier == 1 {
		title = pass.PaidMailTitle
	}
	if title == "" {
		title = pass.Title
	}
	granted := false
	for _, lv := range targets {
		r, ok := pass.RewardFor(lv, tier)
		if !ok {
			continue
		}
		bit := uint64(1) << uint(lv-1)
		if *mask&bit != 0 {
			granted = true // already claimed: idempotent success
			continue
		}
		asset, ok := resolve(r.Item, r.Count)
		if !ok {
			return false, st.view(pass), fmt.Errorf("unsupported pass reward %d", r.Item)
		}
		m := MailAttachment{Template: asset.Template, Count: asset.Count, Kind: asset.Kind, StackLimit: catalog.EffectiveStackLimit(asset.StackLimit)}
		if !(CNMail{Attachment: m}).Supported() {
			return false, st.view(pass), fmt.Errorf("unsupported pass reward kind %d %s", asset.Template, asset.Kind)
		}
		gifts = append(gifts, attendanceItem{asset: m})
		*mask |= bit
		granted = true
	}
	if len(gifts) > 0 {
		var delivery LocalAttendanceResult
		delivery.Through = now.Unix()
		claim := attendanceClaim{key: fmt.Sprintf("passevent:%d:tier%d:%x", pass.Event, tier, *mask), title: title, items: gifts}
		if err = delivery.deliver(ctx, tx, role, account, claim); err != nil {
			return false, view, err
		}
	}
	data, _ := json.Marshal(st)
	if _, err = tx.ExecContext(ctx, `UPDATE pass_event_567 SET state=?,role=? WHERE account=? AND event=?`, string(data), role, account, pass.Event); err != nil {
		return false, view, err
	}
	if err = tx.Commit(); err != nil {
		return false, view, err
	}
	return granted, st.view(pass), nil
}
