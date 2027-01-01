package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
	"dnflocal/internal/tutorial"
	"dnflocal/internal/world"
)

type soloCatalog struct {
	weekly        map[uint32]catalog.Dungeon
	modes         map[byte]map[string][]catalog.Dungeon
	raids         map[byte][]catalog.Dungeon
	legions       map[uint16]catalog.LegionSolo
	legionHP      map[uint32]uint64
	pools         map[byte]map[string][]catalog.RaidReward
	legionRewards map[uint16][]catalog.RaidReward
}

// Keep the snapshot immutable. A missing script disables just that course,
// never a fallback to a different dungeon or another raid's reward pool.
func loadSoloCatalog(a *pvf.Archive, michaela map[uint32]catalog.Dungeon) (soloCatalog, error) {
	var x soloCatalog
	var err error
	var issues []error
	x.raids, err = catalog.ImportRaidRoutes(a)
	issues = append(issues, err)
	if x.raids == nil {
		x.raids = make(map[byte][]catalog.Dungeon)
	}
	if route, e := catalog.ImportInaeRoute(a); e == nil {
		x.raids[13] = route
	} else {
		issues = append(issues, e)
	}
	home, homeErr := catalog.ImportMichaelaHome(a)
	issues = append(issues, homeErr)
	first, e := catalog.ImportDiregieStages(a)
	issues = append(issues, e)
	for _, id := range []byte{14, 15} {
		ids, stages := catalog.DiregieStageOrder(), first
		if id == 15 {
			ids, stages = nil, michaela
			for j := uint32(100005126); j <= 100005136; j++ {
				ids = append(ids, j)
			}
		}
		var route []catalog.Dungeon
		for _, k := range ids {
			if d, ok := stages[k]; ok && d.ID == k {
				if id == 15 {
					d.MinimumFame = home.MinimumFame
				}
				route = append(route, d)
			}
		}
		if len(route) != len(ids) || id == 15 && homeErr != nil {
			issues = append(issues, fmt.Errorf("raid %d missing opening maps", id))
			continue
		}
		tail, e := catalog.ImportSoloRaidTail(a, id, route[0].MinimumFame)
		if e != nil {
			issues = append(issues, e)
			continue
		}
		x.raids[id] = append(route, tail...)
	}
	x.legions, err = catalog.ImportLegionSolo(a)
	issues = append(issues, err)
	x.legionHP = legionMonsterBases(a, x.legions)
	x.legionRewards, err = catalog.ImportLegionRewards(a, x.legions)
	issues = append(issues, err)
	for id := range x.legions {
		if len(x.legionRewards[id]) == 0 {
			delete(x.legions, id)
		}
	}
	x.weekly, _, err = catalog.ImportMichaelaWeekly(a)
	issues = append(issues, err)
	x.modes, err = catalog.ImportRaidDifficultyRoutes(a, x.raids)
	issues = append(issues, err)
	x.pools, err = catalog.ImportRaidDifficultyRewards(a)
	issues = append(issues, err)
	// The weekly route is selected on the board using the time of entry.
	// Keep all four alternatives for validation, only run the active one.
	if len(x.weekly) == 4 && x.modes[15] != nil {
		for id := uint32(100005226); id <= 100005229; id++ {
			x.modes[15]["single"] = append(x.modes[15]["single"], x.weekly[id])
		}
	}
	for id, routes := range x.modes {
		for mode, route := range routes {
			if len(route) == 0 || len(x.pools[id][mode]) == 0 {
				delete(routes, mode)
				issues = append(issues, fmt.Errorf("raid %d/%s missing course or payout", id, mode))
			}
		}
	}
	return x, errors.Join(issues...)
}

func (x soloCatalog) modeCount() int {
	n := 0
	for _, routes := range x.modes {
		n += len(routes)
	}
	return n
}

func (x soloCatalog) raidPool(r gamewire.RaidRoster) []catalog.RaidReward {
	return x.pools[r.Request.Raid][r.Request.Difficulty()]
}

func (m *raidSession) michaelaStages() map[uint32]catalog.Dungeon {
	stages := make(map[uint32]catalog.Dungeon, len(m.course))
	for _, d := range m.course {
		stages[d.ID] = d
	}
	return stages
}

func soloWeek(now time.Time, content uint16) string {
	day := time.Saturday
	if content >= 101 {
		day = time.Thursday
	}
	t := now.In(time.FixedZone("CN", 8*3600)).Add(-6 * time.Hour)
	return t.AddDate(0, 0, -(int(t.Weekday()-day)+7)%7).Format("2006-01-02")
}

func soloLimit(id byte) int {
	switch id {
	case 2, 3, 6, 7:
		return 2
	}
	return 1
}

func soloMail(items []catalog.RaidReward) ([]characters.MailAttachment, error) {
	var out []characters.MailAttachment
	for _, item := range items {
		a := characters.MailAttachment{Equipment: !item.Stackable, Template: item.Item, Kind: item.Kind, Durability: item.Durability, StackLimit: item.StackLimit, Count: item.Count}
		if a.Count == 0 || (a.Equipment && a.Count != 1) {
			return nil, fmt.Errorf("bad solo reward quantity %d", item.Item)
		}
		if item.Stackable {
			limit := catalog.EffectiveStackLimit(a.StackLimit)
			if limit == 0 || (uint64(a.Count)+uint64(limit)-1)/uint64(limit) > 1024 {
				return nil, fmt.Errorf("invalid reward stack %d", a.Template)
			}
			for i, b := range out {
				if !b.Equipment && b.Template == a.Template && b.Count < limit {
					n := min(a.Count, limit-b.Count)
					out[i].Count += n
					a.Count -= n
				}
			}
			for a.Count > limit {
				part := a
				part.Count = limit
				out = append(out, part)
				a.Count -= limit
			}
		}
		if a.Count != 0 {
			out = append(out, a)
		}
	}
	for _, item := range out {
		if !(characters.CNMail{Attachment: item}).Supported() {
			return nil, fmt.Errorf("unsupported clear mail item %d %s", item.Template, item.Kind)
		}
	}
	return out, nil
}

type soloRun struct {
	diregieBudget   *tutorial.RaidReviveBudget
	key             string
	owner           int64
	content         uint16
	stage           int
	encounter       uint64
	started, nextAt time.Time
	stages          []catalog.Dungeon
	result          []characters.MailAttachment
}

func soloRunKey(role int64, content uint16, started time.Time) string {
	return fmt.Sprintf("solo-%d-%d-%d", role, content, started.UnixNano())
}

func (s *soloRun) pay(now time.Time, town *world.Session, role *characters.Role, content uint16, fatigue uint16, costs []characters.DungeonEntryCost, entryLimit uint16, resume ...*characters.LegionResume) ([]gamewire.RaidPacket, error) {
	if role == nil || town == nil || role.ID != town.Role.ID || role.ID <= 0 || content == 0 || s.key != "" || content >= 101 && entryLimit == 0 ||
		len(resume) > 1 || len(resume) != 0 && entryLimit == 0 {
		return nil, fmt.Errorf("unexpected solo entry")
	}
	key := soloRunKey(role.ID, content, now)
	var updates []gamewire.RaidPacket
	if fatigue > 0 || len(costs) > 0 || entryLimit > 0 {
		if town.Store == nil {
			return nil, fmt.Errorf("no entry store")
		}
		var receipt characters.DungeonEntryReceipt
		var err error
		if entryLimit > 0 {
			admission := characters.LegionAdmission{Content: content, Week: soloWeek(now, content), Limit: entryLimit}
			if len(resume) == 1 {
				admission.Resume = resume[0]
			}
			receipt, err = town.Store.ChargeLegionEntry(context.Background(), role.ID, key, fatigue, costs, admission)
			if err == nil && admission.Resume != nil && !receipt.Charged {
				// An existing run must be claimed, never recreated from a
				// fresh party with the same timestamp.
				return nil, characters.ErrLegionResumeConflict
			}
		} else {
			receipt, err = town.Store.ChargeDungeonEntry(context.Background(), role.ID, key, fatigue, costs)
		}
		if err != nil {
			return nil, err
		}
		for _, v := range receipt.Items {
			row := gamewire.StoredItemRecord(v)
			if v.Quantity == 0 {
				row = gamewire.EmptyItemRecord(v.Slot)
			}
			updates = append(updates, gamewire.RaidPacket{ID: 14, Body: gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)})
		}
		role.FatigueUsed, role.Fatigue = receipt.Used, receipt.Limit
		town.Role.FatigueUsed, town.Role.Fatigue = receipt.Used, receipt.Limit
		updates = append(updates, gamewire.RaidPacket{ID: 36, Body: gamewire.FatigueState(receipt.Used, receipt.Limit)})
	}
	*s = soloRun{key: key, started: now, owner: role.ID, content: content}
	return updates, nil
}

// Only the 56.7.15 settlement path refreshes bag and shard balances.
// Older clients continue to receive their existing mail notification.
func (s *soloRun) settle(now time.Time, town *world.Session, content uint16, limit int, rewards []catalog.RaidReward, direct bool) (bool, error) {
	return s.settleRoll(now, town, content, limit, func(roll func(uint64) uint64) ([]catalog.RaidReward, error) {
		return catalog.RollRaidRewards(rewards, roll)
	}, direct)
}

func (s *soloRun) settleRoll(now time.Time, town *world.Session, content uint16, limit int, draw func(func(uint64) uint64) ([]catalog.RaidReward, error), direct ...bool) (bool, error) {
	if s.key == "" || s.content != content || town == nil || town.Store == nil || s.owner != town.Role.ID {
		return false, fmt.Errorf("solo settlement mismatch")
	}
	if len(s.result) == 0 {
		items, err := draw(rand.Uint64N)
		if err != nil {
			return false, err
		}
		s.result, err = soloMail(items)
		if err != nil {
			return false, err
		}
	}
	if len(direct) > 0 && direct[0] {
		return town.Store.SettleSoloDirect(context.Background(), s.owner, s.key, content, soloWeek(now, content), limit, s.result)
	}
	return town.Store.SettleSolo(context.Background(), s.owner, s.key, content, soloWeek(now, content), limit, s.result)
}

func soloNotice(actor uint16, message string) gamewire.RaidPacket {
	return gamewire.RaidPacket{ID: 12, Body: entryNotice(actor, entryDenied(message))}
}

func soloFinished(actor uint16, reward bool) gamewire.RaidPacket {
	if reward {
		return soloNotice(actor, "通关成功！奖励已发放，背包不足的部分可查看邮件。")
	}
	return soloNotice(actor, "通关成功，本周奖励次数已用完。")
}

func (s *soloRun) cleared(scene *tutorial.Session) bool {
	if s.key == "" || scene == nil || !scene.Active || !scene.Raid || !scene.Loaded || !scene.RaidRoomCleared || scene.Role != s.owner || s.stage >= len(s.stages) {
		return false
	}
	d := s.stages[s.stage]
	return scene.Dungeon.ID == d.ID && len(d.Rooms) == 1 && scene.Room.ID == d.Rooms[0].ID
}

// The board determines the first Michaela battle. Keep the remaining normal
// route in script order without mutating the catalog shared by connections.
func (s *soloRun) chooseMichaela(first catalog.Dungeon, route []catalog.Dungeon) {
	s.stages = []catalog.Dungeon{first}
	if first.ID >= 100005226 && first.ID <= 100005229 {
		return
	}
	for _, d := range route {
		if d.ID != first.ID {
			s.stages = append(s.stages, d)
		}
	}
}

func (s *soloRun) stagePacket() gamewire.RaidPacket {
	return soloNotice(uint16(s.owner), fmt.Sprintf("单人攻坚进度 %d/%d，击败本区域首领后将自动前进。", s.stage+1, len(s.stages)))
}

func (s *soloRun) inaeLocation() uint32 {
	loc := [...]uint32{1, 2, 3, 4, 5, 6, 11, 24, 25, 26, 27}
	if s.content != 13 || s.stage >= len(loc) {
		return 0
	}
	return loc[s.stage]
}

func (s *soloRun) arrival(m *raidSession) []gamewire.RaidPacket {
	actor := uint16(s.owner)
	if s.content == 13 {
		return gamewire.InaeEnteredPackets(actor, s.inaeLocation(), s.started)
	}
	id := s.stages[s.stage].ID
	if s.content == 3 || s.content == 6 || s.content == 7 {
		m.roster.Phase = m.roster.Request.LegacyPhase(id)
	}
	if s.content < 13 {
		return gamewire.SoloEnteredPackets(m.roster, s.stages[s.stage].ID)
	}
	return []gamewire.RaidPacket{{ID: 571, Body: gamewire.MichaelaEntered(s.stages[s.stage].ID, actor)}}
}

func (s *soloRun) advance(now time.Time, m *raidSession, town *world.Session, current *tutorial.Session, pool []catalog.RaidReward, direct bool) (*tutorial.Session, []gamewire.RaidPacket, error) {
	if !s.cleared(current) || s.content != uint16(m.rule.Raid) || m.roster.State != 2 || town == nil || town.Role.ID != s.owner || m.roster.Actor != uint16(s.owner) {
		return nil, nil, fmt.Errorf("unconfirmed raid stage")
	}
	var out []gamewire.RaidPacket
	if s.content == 14 && (!m.paidSolo(s) || m.atCamp || m.location == 0) {
		return nil, nil, fmt.Errorf("no active Diregie encounter")
	}
	if s.stage+1 == len(s.stages) {
		earned, err := s.settle(now, town, s.content, soloLimit(m.rule.Raid), pool, direct)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, gamewire.SoloVictoryPackets(m.roster, now.Sub(s.started))...)
		out = append(out, soloFinished(m.roster.Actor, earned))
		m.returnToRecruitment(town)
		out = append(out, exitSolo(current, town, false)...)
		out = append(out, m.leave()...)
		*s = soloRun{}
		return nil, out, nil
	}
	if s.content == 14 {
		packets, err := m.diregieReturn(now, s, town, current, true, false)
		return nil, packets, err
	}
	next, room, err := m.scene(s.stages[s.stage+1], town.Position)
	if err != nil {
		return nil, nil, err
	}
	if life := current.RaidExitLife(); len(life) > 0 {
		out = append(out, gamewire.RaidPacket{ID: 32, Body: life})
	}
	current.Exit()
	s.stage++
	s.nextAt = time.Time{}
	out = append(out, room...)
	out = append(out, s.arrival(m)...)
	return next, append(out, s.stagePacket()), nil
}

func exitSolo(current *tutorial.Session, town *world.Session, ack bool) []gamewire.RaidPacket {
	var out []gamewire.RaidPacket
	if current != nil && current.Raid {
		if life := current.RaidExitLife(); len(life) > 0 {
			out = append(out, gamewire.RaidPacket{ID: 32, Body: life})
		}
		current.Exit()
	}
	return append(out, michaelaTownPackets(town.Role, town.Position, ack)...)
}
