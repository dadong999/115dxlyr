package main

import (
	"fmt"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/tutorial"
	"dnflocal/internal/world"
)

// michaelaJudgmentStartDelay is shorter than the four-second ordinary
// Michaela countdown: the 56.5.15 Judgment countdown expires around three
// seconds after N581/N9, and the live client closes the connection when the
// world snapshot has not arrived at that point.
const michaelaJudgmentStartDelay = 2 * time.Second

// Only the immutable rules are shared by connections. A raid owns one layout
// from countdown through settlement, including any number of camp returns.
type judgmentRun struct {
	board     *catalog.MichaelaJudgmentInstance
	retry     map[uint32]time.Time
	coinsUsed int
	showEnd   time.Time
}

func judgmentView(b *catalog.MichaelaJudgmentInstance) gamewire.JudgmentBoard {
	return gamewire.JudgmentBoard{Catalog: b.Rules, Layout: b.Nodes, Phase: b.Phase, Symbols: b.Symbols, Cleared: b.Cleared}
}

func (m *raidSession) judgmentAdmission(role characters.Role, town *world.Session, home catalog.Dungeon) error {
	j := m.judgment
	if j == nil || !m.roster.Request.MichaelaJudgment() || m.rule.Raid != 15 || j.Channel != 121 ||
		j.Home != home.ID || home.ID != 100005122 || j.Dungeons[j.Home].ID != home.ID || !home.NoFatigue ||
		j.MinimumMembers != 1 || j.WeeklyRewards == 0 || len(j.Cards) == 0 || j.CoinLimit == 0 || j.FinalSeconds == 0 {
		return entryDenied("审判的地图、入场或结算数据不完整，未消耗入场次数。")
	}
	if town == nil || !town.Transient || town.Position.Town != 244 || !m.waitingArea(town.Position.Area) ||
		role.ID != int64(m.roster.Actor) || town.Role.ID != role.ID || m.roster.Key == 0 || town.Store == nil {
		return entryDenied("请在米歇尔攻坚队等候区开始审判。")
	}
	if uint32(role.Level) < max(home.MinimumLevel, j.Dungeons[j.Home].MinimumLevel) || role.Fame < max(home.MinimumFame, j.MinimumFame) {
		return entryDenied("审判开战时等级或名望不足，请检查装备。")
	}
	_, err := m.checkEntry(town, home.EntryFatigue)
	return err
}

func (m *raidSession) startJudgment(now time.Time, r gamewire.RaidRoster, town *world.Session, home catalog.Dungeon) ([]gamewire.RaidPacket, error) {
	role := town.Role
	role.Level, role.Fame = r.Level, r.Fame
	if err := m.judgmentAdmission(role, town, home); err != nil {
		return nil, err
	}
	if r.Party == 0 || uint32(r.Party) > m.judgment.MaxParties || m.battle != nil {
		return nil, entryDenied("审判编队状态异常，请重新创建攻坚队。")
	}
	board, err := m.judgment.NewInstance(nil)
	if err != nil {
		return nil, fmt.Errorf("prepare judgment: %w", err)
	}
	r.State, r.Phase = 1, 0
	packets, err := gamewire.MichaelaJudgmentStartPackets(r)
	if err != nil {
		return nil, err
	}
	// Validate the snapshot before advertising a countdown.
	if _, err = judgmentView(board).WorldPackets(r, now); err != nil {
		return nil, err
	}
	m.battle = &judgmentRun{board: board, retry: make(map[uint32]time.Time)}
	m.roster, m.countdown, m.readyAt = r, now, now.Add(michaelaJudgmentStartDelay)
	return packets, nil
}

func (m *raidSession) enterJudgment(now time.Time, home catalog.Dungeon, town *world.Session, role *characters.Role, s *soloRun) (*tutorial.Session, []gamewire.RaidPacket, error) {
	if role == nil || s == nil || s.key != "" || m.battle == nil || m.battle.board.Rules != m.judgment ||
		m.readyAt.IsZero() || now.Before(m.readyAt) || m.roster.State != 1 || !m.started.IsZero() {
		return nil, nil, fmt.Errorf("invalid judgment countdown")
	}
	if err := m.judgmentAdmission(*role, town, home); err != nil {
		return nil, nil, err
	}
	scene, install, err := m.scene(m.judgment.Dungeons[home.ID], town.Position)
	if err != nil {
		return nil, nil, err
	}
	out, err := judgmentView(m.battle.board).WorldPackets(m.roster, now)
	if err != nil {
		return nil, nil, err
	}
	// The 56.5.15 home has no ticket or fatigue cost. The weekly reward is
	// reserved only on confirmed victory, never on entry or retreat.
	if _, err = s.pay(now, town, role, 15, 0, nil, 0); err != nil {
		return nil, nil, err
	}
	m.roster.State, m.readyAt, m.started = 2, time.Time{}, now
	out = append(out, install...)
	out = append(out, gamewire.RaidPacket{ID: 571, Body: gamewire.MichaelaEntered(home.ID, m.roster.Actor)})
	out = append(out, soloNotice(m.roster.Actor, "审判第一阶段已开始。请在作战地图选择目标，撤退后可再次挑战。"))
	m.scheduleJudgment(s)
	return scene, out, nil
}

func (m *raidSession) activeJudgment(now time.Time, s *soloRun, town *world.Session, cur *tutorial.Session) bool {
	if m.battle == nil || m.judgment == nil || m.battle.board.Rules != m.judgment || !m.roster.Request.MichaelaJudgment() ||
		m.roster.State != 2 || m.roster.Key == 0 || m.roster.Party == 0 || m.rule.Raid != 15 || !m.readyAt.IsZero() ||
		s == nil || s.content != 15 || s.key == "" || s.owner != int64(m.roster.Actor) || s.started.IsZero() ||
		!m.started.Equal(s.started) || now.Before(s.started) || town == nil || !town.Transient || town.Role.ID != s.owner || town.Position.Town != 244 {
		return false
	}
	if m.atCamp {
		return cur == nil && m.location == 0
	}
	if cur == nil || !cur.Active || !cur.Raid || cur.Role != s.owner || cur.Actor != m.roster.Actor {
		return false
	}
	if m.location == 0 {
		return cur.Dungeon.ID == m.judgment.Home
	}
	d, ok := m.battle.board.Target(m.location)
	return ok && d.ID == cur.Dungeon.ID
}

// The socket read deadline is the only timer. Do not replace a combat
// object under a live encounter; catch up when the player returns.
func (m *raidSession) scheduleJudgment(s *soloRun) {
	s.nextAt = time.Time{}
	if m.location == 0 {
		if offset := m.battle.board.NextJudgment(); offset > 0 {
			s.nextAt = s.started.Add(offset)
		}
	} else if !m.battle.showEnd.IsZero() {
		s.nextAt = m.battle.showEnd
	}
	if m.battle.board.Phase != 3 {
		deadline := s.started.Add(gamewire.MichaelaJudgmentDuration)
		if s.nextAt.IsZero() || s.nextAt.After(deadline) {
			s.nextAt = deadline
		}
	}
}

func (m *raidSession) judgmentLife(now time.Time, s *soloRun, cur *tutorial.Session) bool {
	if m.battle == nil || m.battle.board.Phase == 3 || m.location == 0 || cur == nil || !cur.Active ||
		cur.Role != s.owner || !cur.Raid || cur.RaidRoomCleared {
		return false
	}
	if !cur.PlayerDead() {
		m.scheduleJudgment(s)
		return false
	}
	until := now.Add(tutorial.SoloDeathTimeout)
	if !s.nextAt.IsZero() && !until.Before(s.nextAt) {
		return false
	}
	s.nextAt = until
	return true
}

func (m *raidSession) judgmentLoaded(now time.Time, s *soloRun, cur *tutorial.Session) {
	if m.battle == nil || m.battle.board.Phase != 3 || !m.battle.showEnd.IsZero() ||
		m.location != 300 || cur == nil || !cur.Raid || !cur.Loaded || cur.Role != s.owner || cur.RaidRoomCleared {
		return
	}
	m.battle.showEnd = now.Add(time.Duration(m.judgment.FinalSeconds) * time.Second)
	m.scheduleJudgment(s)
}

func (m *raidSession) judgmentBossCleared(cur *tutorial.Session) bool {
	if m.battle == nil || m.location == 0 || cur == nil || !cur.Active || !cur.Raid || !cur.Loaded || !cur.RaidRoomCleared ||
		cur.Actor != m.roster.Actor || cur.Role != int64(cur.Actor) || [2]byte{cur.Room.X, cur.Room.Y} != cur.Dungeon.Boss {
		return false
	}
	for _, p := range m.battle.board.Nodes {
		if p.Location != m.location || p.Dungeon != cur.Dungeon.ID {
			continue
		}
		for _, a := range cur.Room.Monsters {
			if a.Template == p.Boss && a.Rank == 3 && cur.Dead[uint16(4096+a.Row)] {
				return true
			}
		}
	}
	return false
}

func (m *raidSession) judgmentScene(s *soloRun, town *world.Session, d catalog.Dungeon) (*tutorial.Session, []gamewire.RaidPacket, error) {
	scene, install, err := m.scene(d, town.Position)
	if err != nil {
		return nil, nil, err
	}
	if d.ID != m.judgment.Home {
		scene.SetLegionLife(fmt.Sprintf("%s-judgment-%d", s.key, s.encounter+1), max(0, int(m.judgment.CoinLimit)-m.battle.coinsUsed), false)
		// Retain the verified boss room until the delayed clear is applied.
		scene.RaidExitAllowed = func(_, _ [2]byte, adjacent bool) bool {
			return adjacent && !scene.RaidRoomCleared
		}
	}
	return scene, install, nil
}

// The source assigns 144 and 156 the same retry group. Zero means that
// only the failed dungeon receives this cooldown.
func (b *judgmentRun) cooldownKey(id uint32) uint32 {
	if group := b.board.Rules.RetryGroups[id]; group != 0 {
		return group
	}
	return id
}
