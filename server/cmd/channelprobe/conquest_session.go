package main

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/tutorial"
	"dnflocal/internal/world"
)

type conquestPhase byte

const (
	conquestIdle conquestPhase = iota
	conquestParty
	conquestCountdown
	conquestPlaying
	conquestRetreated
	conquestCleared
	conquestRewarded
)

type conquestSession struct {
	course                                 *conquestCourse
	key                                    uint32
	owner                                  int64
	matching                               bool
	party                                  []byte
	phase                                  conquestPhase
	view                                   gamewire.ConquestState
	route                                  []catalog.ConquestStage
	mazes                                  []catalog.Dungeon
	stage                                  int
	run                                    string
	encounter                              int
	paid                                   bool
	scene                                  *tutorial.Session
	start, deadline, stageDeadline, nextAt time.Time
	coinsBefore                            uint32
	extra                                  conquestEvents
	prize                                  []characters.MailAttachment
	result                                 []gamewire.RaidPacket
	gateKilled                             bool
	bonusCoins                             int
}

type conquestClient struct {
	course  *conquestCourse
	role    *characters.Role
	town    *world.Session
	key     uint32
	names   *sql.DB
	blocked bool
}

func (s *conquestSession) handles(id uint16, p []byte) bool {
	switch id {
	case 12, 2315:
		return true
	case 2285:
		return len(p) != 0 // empty C2285 is the ordinary exit briefing
	case 2423:
		return s.view.Content == 37 && s.phase == conquestPlaying
	case 13, 1736, 1646, 2268, 2269, 2270, 2271, 2272, 2273, 2275, 2277, 2278, 2316, 2372, 2392, 2422, 2424:
		return s.key != 0
	case 42, 72:
		return s.scene != nil || s.phase == conquestRewarded
	case 46, 69, 70, 71, 1426:
		return s.phase == conquestRewarded || s.phase == conquestCleared
	}
	return false
}

func (s *conquestSession) board(now time.Time) ([]gamewire.RaidPacket, error) {
	until := s.deadline
	switch s.phase {
	case conquestCountdown:
		s.view.Phase = 1
		until = s.nextAt
	case conquestPlaying, conquestRetreated:
		s.view.Phase = 2
	case conquestCleared:
		s.view.Phase, s.view.Outcome = 3, 1
	case conquestRewarded:
		s.view.Phase, s.view.Outcome = 5, 1
	}
	s.view.Retreated = s.phase == conquestRetreated
	if !until.IsZero() {
		s.view.Deadline = until.Unix()
		s.view.RemainingSeconds = uint32(max(0, (until.Sub(now)+time.Second-1)/time.Second))
	}
	if s.view.Content == 37 && s.phase == conquestCountdown && !s.deadline.IsZero() {
		s.view.Deadline = s.deadline.Unix()
	}
	if s.scene != nil {
		s.view.CoinsUsed = s.coinsBefore + uint32(s.scene.RaidCoinsUsed())
		s.view.RemainingCoins = uint32(max(0, s.coinLimit()-int(s.view.CoinsUsed)))
	}
	s.eventTimers(now)
	return s.view.Packets()
}

func (s *conquestSession) withBoard(now time.Time, out ...gamewire.RaidPacket) ([]gamewire.RaidPacket, error) {
	state, err := s.board(now)
	if err != nil {
		return nil, err
	}
	return append(out, state...), nil
}

func (s *conquestSession) timer() time.Time {
	at := s.nextAt
	if s.phase == conquestPlaying || s.phase == conquestRetreated {
		for _, v := range []time.Time{s.deadline, s.stageDeadline, s.sceneDefeat()} {
			if !v.IsZero() && (at.IsZero() || v.Before(at)) {
				at = v
			}
		}
	}
	return at
}
func (s *conquestSession) sceneDefeat() time.Time {
	if s.scene != nil {
		return s.scene.LegionDefeatAt()
	}
	return time.Time{}
}

func conquestAdmission(r catalog.Conquest, d catalog.Dungeon, names *sql.DB) characters.ConquestAdmission {
	return characters.ConquestAdmission{Content: r.Content, CounterDungeon: r.CounterDungeon, WeeklyEntries: r.WeeklyEntries, WeeklyRewards: r.WeeklyRewards, Fatigue: r.Fatigue, Costs: orderEntryCosts(d, names)}
}

func (c conquestClient) validate() error {
	if c.blocked || c.course == nil || c.role == nil || c.role.ID < 1 || c.role.ID >= 65535 || c.key == 0 || c.town == nil || c.town.Store == nil || !c.town.Transient || c.town.Role.ID != c.role.ID || c.town.Position.Town != c.course.rule.Recruiting.Town {
		return entryDenied("请在对应的征讨频道操作。")
	}
	return nil
}

func (c conquestClient) eligible() error {
	rule := c.course.rule
	if c.role.Level < rule.MinimumLevel || c.role.Fame < rule.Fame {
		return entryDenied(fmt.Sprintf("%s需要%d级、名望%d，当前名望%d。", rule.Name, rule.MinimumLevel, rule.Fame, c.role.Fame))
	}
	if rule.RequiredQuest != 0 {
		if c.town.Catalog == nil {
			return fmt.Errorf("missing quest source")
		}
		list, err := c.town.Store.Quests(context.Background(), c.role.ID, c.town.Catalog.Source.Checksum)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(list, func(q characters.QuestState) bool {
			return uint32(q.ID) == rule.RequiredQuest && q.Status == "completed" && q.Remaining == 0
		}) {
			if rule.RequiredQuest == 22600 {
				return entryDenied("请按顺序完成外传任务 22599、22600，再创建噩梦队伍。")
			}
			return entryDenied(fmt.Sprintf("%s需要先完成前置任务 %d。", rule.Name, rule.RequiredQuest))
		}
	}
	return nil
}

func (s *conquestSession) create(now time.Time, c conquestClient, p []byte) ([]gamewire.RaidPacket, error) {
	req, err := gamewire.DecodeConquestParty(p)
	if err != nil {
		return nil, err
	}
	rule := c.course.rule
	if req.Content != rule.Content || s.key != 0 || c.town.Position.Area != rule.Recruiting.Area {
		return nil, entryDenied("请在对应的征讨招募区创建队伍。")
	}
	if err = c.eligible(); err != nil {
		return nil, err
	}
	entries, rewards, err := c.town.Store.ConquestRemaining(context.Background(), c.role.ID, conquestAdmission(rule, catalog.Dungeon{}, nil), now)
	if err != nil {
		return nil, err
	}
	if entries == 0 {
		return nil, entryDenied("该征讨地下城本周入场次数已用完。")
	}
	out, err := gamewire.ConquestPartyPackets(c.key, uint16(c.role.ID), p, entries, rewards)
	if err != nil {
		return nil, err
	}
	*s = conquestSession{course: c.course, key: c.key, owner: c.role.ID, phase: conquestParty, matching: req.Matching, view: gamewire.ConquestState{Content: req.Content}}
	s.party = slices.Clone(p)
	if rewards == 0 {
		out = append(out, soloNotice(uint16(s.owner), "本期奖励次数已用完，继续挑战仍会消耗入场次数和疲劳。"))
	}
	return append(out, legionMove(c.town, rule.Waiting.Area, rule.Waiting.X, rule.Waiting.Y)...), nil
}

func pickConquestMaze(stage catalog.ConquestStage) (catalog.Dungeon, error) {
	var total uint64
	for _, d := range stage.Mazes {
		total += uint64(max(1, d.MazeWeight))
	}
	if total == 0 {
		return catalog.Dungeon{}, fmt.Errorf("no maze for %d", stage.DungeonID)
	}
	n := rand.Uint64N(total)
	for _, d := range stage.Mazes {
		weight := uint64(max(1, d.MazeWeight))
		if n < weight && d.ID == stage.DungeonID && len(d.Rooms) > 0 {
			return d, nil
		}
		if n < weight {
			break
		}
		n -= weight
	}
	return catalog.Dungeon{}, fmt.Errorf("invalid maze for %d", stage.DungeonID)
}

func (s *conquestSession) begin(now time.Time, c conquestClient, req gamewire.ConquestCommand) ([]gamewire.RaidPacket, error) {
	r := s.course.rule
	if req.Content != r.Content || c.town.Position.Area != r.Waiting.Area {
		return nil, entryDenied("请在征讨准备区开始当前副本。")
	}
	ack := gamewire.ConquestStartResponse(0)
	switch s.phase {
	case conquestCountdown, conquestPlaying:
		return s.withBoard(now, ack)
	case conquestRetreated:
		if !s.paid || !now.Before(s.deadline) {
			return nil, entryDenied("本次征讨已结束。")
		}
		if err := c.eligible(); err != nil {
			return nil, err
		}
		out, e := s.enter(now, c, s.stage)
		if e != nil {
			return nil, e
		}
		return append([]gamewire.RaidPacket{ack}, out...), nil
	case conquestParty:
	default:
		return nil, entryDenied("请先退出上一次征讨。")
	}
	if err := c.eligible(); err != nil {
		return nil, err
	}
	rotation := r.RotationIndex(now)
	route := r.RouteAt(rotation)
	if len(route) == 0 {
		return nil, fmt.Errorf("no active conquest route")
	}
	mazes := make([]catalog.Dungeon, len(route))
	for i, x := range route {
		d, err := pickConquestMaze(x)
		if err != nil {
			return nil, err
		}
		mazes[i] = d
	}
	if err := c.town.Store.CheckConquestEntry(context.Background(), s.owner, conquestAdmission(r, mazes[0], c.names), now); err != nil {
		return nil, err
	}
	s.view = gamewire.ConquestState{Content: r.Content, Rotation: uint32(rotation), RemainingCoins: uint32(r.CoinLimit), Dungeon: mazes[0].ID, KeyGauge: 1, HiddenNamedAlive: r.HiddenNamed != 0}
	s.route, s.mazes = route, mazes
	s.run = fmt.Sprintf("conquest-%d-%d-%d", s.owner, r.Content, now.UnixNano())
	startDelay := time.Duration(r.StartSeconds) * time.Second
	// The Final Trial loading screen closes the connection about 2.5s after
	// N2867 when no room packets have arrived yet; keep its preparation window
	// shorter than the client's own 3s countdown so N23/N28/N29 land in time.
	if r.Content == 37 && startDelay > 1200*time.Millisecond {
		startDelay = 1200 * time.Millisecond
	}
	s.phase, s.nextAt = conquestCountdown, now.Add(startDelay)
	// C# keeps the full run deadline while preparing; the Final Trial client
	// reads it from N2867 even during the countdown.
	s.deadline = now.Add(startDelay + time.Duration(r.TimeLimitSeconds)*time.Second)
	s.setupBoard()
	return s.withBoard(now, ack)
}

func (s *conquestSession) enter(now time.Time, c conquestClient, stage int) ([]gamewire.RaidPacket, error) {
	if stage < 0 || stage >= len(s.mazes) || s.run == "" {
		return nil, fmt.Errorf("invalid conquest stage %d", stage)
	}
	r, d := s.course.rule, s.mazes[stage]
	if r.Content == 35 && s.view.SavePoint > 0 && int(s.view.SavePoint) < len(r.SavePoints) {
		d.Start = r.SavePoints[s.view.SavePoint]
	}
	m := raidSession{roster: gamewire.RaidRoster{Actor: uint16(s.owner)}}
	scene, packets, err := m.scene(d, c.town.Position)
	if err != nil {
		return nil, err
	}
	var out []gamewire.RaidPacket
	if !s.paid {
		if err = c.eligible(); err != nil {
			return nil, err
		}
		receipt, err := c.town.Store.ChargeConquestEntry(context.Background(), s.owner, s.run, conquestAdmission(r, d, c.names), now)
		if err != nil {
			return nil, err
		}
		s.paid = true
		s.start, s.deadline = now, now.Add(time.Duration(r.TimeLimitSeconds)*time.Second)
		for _, item := range receipt.Items {
			row := gamewire.StoredItemRecord(item)
			if item.Quantity == 0 {
				row = gamewire.EmptyItemRecord(item.Slot)
			}
			out = append(out, gamewire.RaidPacket{ID: 14, Body: gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)})
		}
		c.role.FatigueUsed, c.role.Fatigue = receipt.Used, receipt.Limit
		c.town.Role.FatigueUsed, c.town.Role.Fatigue = receipt.Used, receipt.Limit
		out = append(out, gamewire.RaidPacket{ID: 36, Body: gamewire.FatigueState(receipt.Used, receipt.Limit)})
	}
	if s.scene != nil {
		s.view.CoinsUsed = s.coinsBefore + uint32(s.scene.RaidCoinsUsed())
	}
	s.phase, s.stage, s.scene = conquestPlaying, stage, scene
	s.view.Floor, s.view.Dungeon = uint32(stage), d.ID
	s.extra = conquestEvents{}
	s.nextAt, s.stageDeadline = time.Time{}, time.Time{}
	s.encounter++
	s.stageRules(now)
	s.coinsBefore = s.view.CoinsUsed
	scene.Store = c.town.Store
	scene.SetLegionLife(fmt.Sprintf("%s-%d", s.run, s.encounter), max(0, s.coinLimit()-int(s.coinsBefore)), false)
	scene.RaidExitAllowed = s.allowMove
	state, err := s.board(now)
	if err != nil {
		return nil, err
	}
	out = append(out, state...)
	return append(out, packets...), nil
}

func (s *conquestSession) retreat(now time.Time, c conquestClient, cmd uint16) ([]gamewire.RaidPacket, error) {
	if !s.paid || s.phase != conquestPlaying || s.scene == nil {
		return nil, entryDenied("当前无法撤退。")
	}
	s.view.CoinsUsed = s.coinsBefore + uint32(s.scene.RaidCoinsUsed())
	out := exitSolo(s.scene, c.town, cmd == 42)
	if cmd == 72 {
		out = append([]gamewire.RaidPacket{gamewire.MichaelaRetreatAck()}, out...)
	}
	s.scene, s.phase = nil, conquestRetreated
	s.stageDeadline = time.Time{}
	if s.view.Content == 37 {
		s.stage = 0
		s.rollTrial()
	}
	out = append(out, soloNotice(uint16(s.owner), "已撤退，重新开始可继续本次征讨，不会重复扣除入场费用。"))
	return s.withBoard(now, out...)
}

func (s *conquestSession) leave(c conquestClient, cmd uint16) []gamewire.RaidPacket {
	var out []gamewire.RaidPacket
	if cmd == 1736 {
		out = append(out, gamewire.ConquestCommandResponse(cmd, gamewire.ConquestCommand{}, 0))
	}
	if cmd == 72 {
		out = append(out, gamewire.MichaelaRetreatAck())
	}
	r := s.course.rule.Recruiting
	c.town.Position = characters.Position{Town: r.Town, Area: r.Area, X: r.X, Y: r.Y}
	if s.paid {
		s.view.Phase = 14
		if s.phase != conquestRewarded {
			s.view.Outcome = 2
		}
		state, _ := s.view.Packets()
		out = append(out, state...)
	}
	out = append(out, exitSolo(s.scene, c.town, cmd == 42)...)
	out = append(out, gamewire.ConquestLeavePackets(s.key)...)
	*s = conquestSession{}
	return out
}
