package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/tutorial"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// Owned by the connection loop. No timer goroutine writes into a game socket.
type activitySession struct {
	trialMissions567     bool
	championshipLogin567 int64
	championshipLevel567 byte
	championshipKey567   int
	championshipShown567 bool
	boardRefresh567      time.Time
	dayRefresh567        time.Time
	ascensionSource567   string
	passes567            map[uint32]*characters.PassPlan567
	eligiblePass567      *characters.PassPlan567
	v567                 bool
	attendance           localAttendanceSession
	miracle              *catalog.MiracleNote
	role                 int64
	observed             time.Time
	store                *characters.Store
	send                 attendanceSender
	log                  func(map[string]any)
}

func (s *activitySession) report(action string, err error) {
	if err != nil && s.log != nil {
		s.log(map[string]any{"kind": "local_activity_error", "role": s.role, "action": action, "error": err.Error()})
	}
}

func (s *activitySession) login(a *localActivities, store *characters.Store, r characters.Role, channel uint32, road *catalog.PrimevalRoad, send attendanceSender, log func(map[string]any)) {
	if a == nil {
		return
	}
	s.stop()
	now := time.Now()
	*s = activitySession{role: r.ID, observed: now, store: store, send: send, log: log, miracle: a.miracle, v567: a.v567}
	if a.v567 && len(a.passes567) > 0 {
		if err := store.OpenPass567(context.Background()); err != nil {
			s.report("pass-init", err)
		} else {
			s.passes567 = a.passes567
			for _, plan := range s.passes567 {
				if uint32(r.Profession) == plan.Job && uint32(r.Growth) == plan.Growth {
					s.eligiblePass567 = plan
					st, err := store.ApplyPass567(context.Background(), r.ID, plan, characters.PassAction567{At: now, Visit: true})
					s.report("pass-login", err)
					if err == nil && st.Role == r.ID && st.Eligible {
						s.report("pass-login-profile", syncNativeCharacterPassBound567(store, plan, send, log))
					}
				}
			}
		}
	}
	// Track confirmed raid and conquest clears on their own channels.
	// The calendar, town popups and login rewards belong to ordinary channels.
	if channel != 22 {
		if a.v567 {
			return
		}
		switch channel {
		case 8, 137, 13, 138:
			sent, err := store.ArenaS9Login(context.Background(), r.ID, channel, now)
			s.report("arena-s9-visit", err)
			if sent {
				log(map[string]any{"kind": "arena_s9_visit_mail", "role": r.ID, "channel": channel})
			}
		}
		return
	}
	if road != nil {
		n, err := store.RoadSearchLogin(context.Background(), r.ID, road, now)
		s.report("road-login", err)
		if n > 0 {
			log(map[string]any{"kind": "road_search_login_mail", "role": r.ID, "count": n})
		}
	}
	s.report("attendance-login", s.attendance.login(a.attendance, store, r, now, send))
	if s.v567 && s.attendance.plan != nil {
		s.trialMissions567 = a.trialMissions567
		s.championshipLogin567 = now.UnixNano()
		s.championshipLevel567 = r.Level
		s.settleChampionship567(now)
		s.refreshDay567(now)
	}
	e := characters.MiracleNoteEvent{Login: true, CarnivalEvent: characters.CarnivalEvent{Key: fmt.Sprintf("login:%d", (now.Unix()+7200)/86400), At: now, Fame: r.Fame}}
	s.report("miracle-login", s.note(e))
	s.properDaily(e)
}

func (s *activitySession) properDaily(e characters.ProperDailyEvent) {
	if s.v567 { // 374 and 2791 are both from before August.
		return
	}
	ids, err := s.store.RecordProperDaily(context.Background(), s.role, e)
	s.report("proper-daily", err)
	if len(ids) > 0 {
		s.log(map[string]any{"kind": "proper_daily_mail", "role": s.role, "items": ids})
	}
}

func (s *activitySession) note(e characters.MiracleNoteEvent) error {
	if s.role == 0 || s.miracle == nil {
		return nil
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	ids, err := s.store.RecordMiracleNote(context.Background(), s.role, s.miracle, e)
	if len(ids) > 0 {
		s.log(map[string]any{"kind": "miracle_note_mail", "role": s.role, "items": ids})
	}
	return err
}

func (s *activitySession) record(e characters.CarnivalEvent) error {
	if s.role == 0 || e.Key == "" {
		return nil
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	ids, err := s.store.RecordCarnival(context.Background(), s.role, e)
	if s.v567 && err == nil && (e.OnlineSeconds > 0 || e.ProperClear || e.ConquestClear) {
		s.report("new-year", s.year567(e))
	}
	if (err == nil && e.OnlineSeconds > 0) || e.Fatigue > 0 {
		progress := characters.MiracleNoteEvent{CarnivalEvent: e}
		s.report("miracle-time", s.note(progress))
		s.properDaily(progress)
	}
	if len(ids) > 0 {
		s.log(map[string]any{"kind": "activity_reward_mail", "role": s.role, "items": ids})
	}
	return err
}

func (s *activitySession) tick(now time.Time, force bool) {
	if s.role == 0 {
		return
	}
	if !force && s.v567 && s.attendance.plan != nil {
		s.tickPanels567(now)
	}
	seconds := int(now.Sub(s.observed) / time.Second)
	if !force && seconds < 30 {
		return
	}
	// Only the regular 56.7 clock should push honey-time progress. A forced
	// flush may be running during logout or after the socket is closed.
	var clockSend attendanceSender
	if s.v567 && !force {
		clockSend = s.send
	}
	s.report("attendance-clock", s.attendance.tick(now, clockSend))
	if seconds <= 0 {
		return
	}
	// Split online time on actual observed intervals; a reconnect starts a new clock.
	until := s.observed.Add(time.Duration(seconds) * time.Second)
	err := s.record(characters.CarnivalEvent{Key: fmt.Sprintf("time:%d:%d", s.observed.UnixNano(), until.UnixNano()), At: now, OnlineSeconds: seconds})
	s.report("carnival-clock", err)
	if err == nil {
		s.observed = until
	}
}

func (s *activitySession) stop() {
	if s.role == 0 {
		return
	}
	now := time.Now()
	s.tick(now, true)
	s.report("attendance-stop", s.attendance.stop(now))
	*s = activitySession{}
}

func (s *activitySession) groupClear(run string, conquest, legion bool, fame, content uint32) {
	if s.role == 0 || run == "" {
		return
	}
	kind := "raid"
	if conquest {
		kind = "conquest"
	} else if legion {
		kind = "legion"
	}
	e := characters.MiracleNoteEvent{CarnivalEvent: characters.CarnivalEvent{At: time.Now(), Key: kind + ":" + run, RaidClear: !conquest, ConquestClear: conquest, LegionClear: legion, Fame: fame}}
	switch {
	case conquest:
		e.Conquest = content
	case legion:
		e.Legion = content
	default:
		e.Raid = content
	}
	s.report(kind, s.record(e.CarnivalEvent))
	s.report("miracle-"+kind, s.note(e))
	s.romeo567(e)
}

// Use server-committed fatigue and completion transitions, never a player's
// request for entry, a return-to-town action or a dropped item.
func (s *activitySession) ordinary(r characters.Role, d *tutorial.Session, completed bool, used uint16) {
	if s.role == 0 || s.role != r.ID || d == nil || d.Role != r.ID || !d.Normal || d.Raid || d.Odyssey || d.Run == "" {
		return
	}
	if d.FatigueUsed > used {
		s.passGain567(fmt.Sprintf("fatigue:%s:%d", d.Run, d.FatigueUsed), map[string]uint32{"Use_Fatigue": uint32(d.FatigueUsed - used)})
		s.report("fatigue", s.record(characters.CarnivalEvent{Key: fmt.Sprintf("fatigue:%s:%d", d.Run, d.FatigueUsed), Fatigue: int(d.FatigueUsed - used), Fame: r.Fame}))
	}
	if completed || !d.Completed {
		return
	}
	road := d.Dungeon.ID == catalog.PrimevalRoadDungeonID
	// A level-matched paid normal dungeon or the level 115 event dungeon.
	level := uint32(r.Level)
	proper := road || (d.Dungeon.MinimumLevel > 0 && level >= d.Dungeon.MinimumLevel && level-d.Dungeon.MinimumLevel <= 10 && !d.Dungeon.NoFatigue)
	e := characters.MiracleNoteEvent{Dungeon: d.Dungeon.ID, CarnivalEvent: characters.CarnivalEvent{Key: "clear:" + d.Run, At: time.Now(), ProperClear: proper, PrimevalClear: road, Fame: r.Fame}}
	if proper || d.Dungeon.ID == 100005014 {
		s.properDaily(e)
	}
	if proper {
		s.report("attendance-clear", s.attendance.clear(d.Run, time.Now(), s.send))
		s.report("carnival-clear", s.record(e.CarnivalEvent))
		for _, room := range d.RoomDead {
			for id, dead := range room {
				if dead && id >= 4096 && id < 12288 {
					e.ProperKills++
				}
			}
		}
	}
	s.report("miracle-clear", s.note(e))
	if s.eligiblePass567 != nil {
		g := map[string]uint32{}
		if proper {
			g["DungeonClear_ProperLevel"] = 1
		}
		if d.Dungeon.ID == 100005014 {
			g["ClearEndkeeperOfOrder"] = 1
		}
		if d.BossTarget != 0 {
			g["Kill_BossMonster"] = 1
		}
		for _, room := range d.RoomDead {
			for id, dead := range room {
				if dead && id >= 4096 && id < 12288 {
					g["Kill_Monster"]++
				}
			}
		}
		s.passGain567("clear:"+d.Run, g)
	}
	s.romeo567(e)
}

func (s *activitySession) acquired(d *tutorial.Session, p []byte, resolve func(uint32) (catalog.Item, bool)) {
	if s.role == 0 || d.Role != s.role || d.Dungeon.ID != 100005014 || len(p) < 4 {
		return
	}
	obj := binary.LittleEndian.Uint32(p)
	drop := d.Drops[obj]
	if !drop.Collected || drop.Gold != 0 || drop.Template == 0 {
		return
	}
	def := drop.Definition
	if def == nil {
		it, ok := resolve(drop.Template)
		if !ok {
			return
		}
		def = &it
	}
	if def.Stackable || def.ID != drop.Template {
		return
	}
	s.report("miracle-pickup", s.note(characters.MiracleNoteEvent{Dungeon: d.Dungeon.ID, Acquired: []catalog.Item{*def}, CarnivalEvent: characters.CarnivalEvent{Key: fmt.Sprintf("pickup:%s:%d", d.Run, obj)}}))
}

func activityChat(p []byte, actor uint16) string {
	if len(p) == 0 || p[0] != 0 && p[0] != 3 {
		return ""
	}
	return chatTextCN(p, actor)
}

func summonerPresetChat(p []byte, actor uint16) bool {
	return len(p) > 0 && (p[0] == 0 || p[0] == 2) && chatTextCN(p, actor) == "召唤师自动加点"
}

func chatTextCN(p []byte, actor uint16) string {
	if len(p) < 16 || len(p)%16 != 0 {
		return ""
	}
	sender := binary.LittleEndian.Uint16(p[1:])
	n := binary.LittleEndian.Uint32(p[7:])
	if n < 1 || n > 508 || int(n) > len(p)-11 || sender != 0 && sender != actor || len(bytes.Trim(p[11+n:], "\x00")) > 0 {
		return ""
	}
	raw := bytes.TrimSuffix(p[11:11+n], []byte{0})
	if bytes.IndexByte(raw, 0) >= 0 {
		return ""
	}
	text, err := simplifiedchinese.GBK.NewDecoder().String(string(raw))
	if err != nil || strings.ContainsRune(text, '�') {
		return ""
	}
	return strings.TrimSpace(text)
}

func (s *activitySession) handle(op uint16, p []byte, seq uint16, now time.Time) (bool, error) {
	if s.v567 && s.role > 0 && op == 2486 {
		if event, closed := gamewire.RetiredOrdinaryPassClaim567(p, now); closed {
			if s.log != nil {
				s.log(map[string]any{"kind": "ordinary_pass_retired", "event": event, "role": s.role})
			}
			return true, s.send(1, 2486, make([]byte, 8))
		}
	}
	if s.role == 0 || s.attendance.plan == nil {
		return false, nil
	}
	if s.v567 && (op == 680 || op == 681) && len(p) >= 4 {
		switch binary.LittleEndian.Uint32(p) {
		case 365:
			return true, s.yearRequest567(op, p, now)
		case romeoEvent567:
			if s.trialMissions567 {
				return true, s.trialRequest567(op, p, now)
			}
			return s.handleRomeoPanel567(op, p, now)
		case 2877:
			return true, s.championshipRequest567(op, p, seq, now)
		case 2799:
			if op == 680 && s.ascensionSource567 != "" && s.isAscensionClaim567(p) {
				s.claimAscension567(s.ascensionSource567)
				return true, nil
			}
			return true, s.send(1, op, attendanceReply(op, characters.LocalAttendanceAction{Event: 2799}, 8))
		}
	}
	if s.v567 && op == 680 && len(p) >= 4 && binary.LittleEndian.Uint32(p) == 878 {
		return true, s.carnivalClaim(p, now)
	}
	if req, ok := gamewire.ParseCharacterPass567(op, p); ok && s.passes567[req.Event] != nil {
		if s.log != nil {
			s.log(map[string]any{"kind": "pass_panel_request", "activity": req.Event, "role": s.role, "command": op, "words": req.Words})
		}
		if err := s.send(1, op, gamewire.CharacterPassReply567(op, req, 8)); err != nil {
			return true, err
		}
		return true, s.passCommand567(s.passes567[req.Event], nil, now)
	}
	if op == 680 || op == 681 {
		return s.attendance.handle(op, p, now, s.send, seq)
	}
	if op != 17 {
		return false, nil
	}
	text := activityChat(p, uint16(s.role))
	if text == "" {
		return false, nil
	}
	ctx := context.Background()
	var msg string
	var err error
	if s.v567 {
		if ok, e := s.passChat567(text, now); ok {
			return true, e
		}
		if handled, e := s.handle567(ctx, text, now, seq); handled {
			return true, e
		}
	}
	switch strings.TrimPrefix(text, "/") {
	case "活动", "活动帮助":
		msg = "输入签到、在线、周签、乐团、太初、彩莲、嘉年华、米拉蔻、每周挑战来查看进度。发送「彩莲 1 3」可选第1和第3格。奖励请查收邮件。"
		if s.v567 {
			msg = "输入签到、在线、周签、乐团、通行券、太初、彩莲、嘉年华、新年、周末、罗米奥、登仙录、争霸赛或倒计时查看进度。发送「彩莲 1 3」可选第1和第3格。奖励请查收邮件。"
		}
	case "每周挑战", "冒险小惊喜":
		if s.v567 {
			msg = "此活动早于2026年8月，已关闭。"
			break
		}
		s.tick(now, true)
		msg, err = s.store.ProperDailyStatus(ctx, s.role, now)
	case "太初", "太初之路":
		msg, err = s.store.RoadSearchStatus(ctx, s.role, now)
	case "米拉蔻", "探索笔记":
		if s.v567 {
			msg = "此活动早于2026年8月，已关闭。"
			break
		}
		msg, err = s.store.MiracleNoteStatus(ctx, s.role, now)
	default:
		if guide, ok := characters.MiracleNoteGuide(text); ok {
			if s.v567 {
				msg = "此活动早于2026年8月，已关闭。"
				break
			}
			notice, err := gamewire.SystemNotice(uint16(s.role), guide)
			if err != nil {
				return true, err
			}
			if err = s.send(0, 12, notice); err != nil {
				return true, err
			}
			return true, s.note(characters.MiracleNoteEvent{CarnivalEvent: characters.CarnivalEvent{Chat: text, At: now, Key: "guide:" + text[len(text)-1:]}})
		}
		if !characters.IsCarnivalCommand(text) {
			return s.attendance.chat(text, now, s.send)
		}
		s.tick(now, true)
		key := fmt.Sprintf("chat:%d:%d", now.UnixNano(), seq)
		if err = s.record(characters.CarnivalEvent{Key: key, Chat: text, At: now}); err == nil {
			msg, err = s.store.CarnivalStatus(ctx, s.role, now, text)
		}
	}
	if err != nil {
		var bad *characters.CarnivalInputError
		if errors.As(err, &bad) {
			msg = bad.Error()
		} else {
			s.report("command", err)
			msg = "活动操作暂未完成，请稍后重试。"
		}
	}
	notice, err := gamewire.SystemNotice(uint16(s.role), msg)
	if err != nil {
		return true, err
	}
	return true, s.send(0, 12, notice)
}

// The observed C680 contains only (event, mission index). Account progress
// and the original delivery come from the store, never from client counters.
func (s *activitySession) carnivalClaim(body []byte, now time.Time) error {
	req := characters.LocalAttendanceAction{Event: 878}
	if len(body) != 8 {
		return s.send(1, 680, attendanceReply(680, req, 8))
	}
	req.Group = binary.LittleEndian.Uint32(body[4:])
	// Include the final seconds before a click on the 30-minute boundary.
	// A second click at the same time contributes no additional seconds.
	s.tick(now, true)
	msg, delivered, err := s.store.CarnivalMissionStatus(context.Background(), s.role, now, req.Group)
	if err != nil {
		var invalid *characters.CarnivalInputError
		if errors.As(err, &invalid) {
			msg = invalid.Error()
		} else {
			s.report("carnival-mission", err)
			msg = "暂时无法查询嘉年华任务，请稍后重试。"
		}
	}
	code := uint16(8)
	if delivered {
		code = 0
	}
	if err = s.send(1, 680, attendanceReply(680, req, code)); err != nil {
		return err
	}
	notice, err := gamewire.SystemNotice(uint16(s.role), msg)
	if err != nil {
		return err
	}
	return s.send(0, 12, notice)
}
