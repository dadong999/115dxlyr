package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
	"fmt"
	"math"
	"time"
)

// A single exact C2351 from the old native room can be queued while
// the all-dead exit packet series is being processed. This transient receipt
// has no authority to observe damage, reopen the run or grant rewards.
type worldBossExitPoll567 struct {
	course                                 *conquestCourse
	owner                                  int64
	key                                    uint32
	conn, run                              string
	until                                  time.Time
	digest                                 [32]byte
	gauge                                  []byte
	scoreExpected, pollReplayed, scoreSeen bool
	scoreDigest                            [32]byte
	priorPoll                              []byte
	frozenDamage                           uint64
	terminalPollSeen                       bool
	terminalPollDigest                     [32]byte
	retreatUntil                           time.Time
}

// The old self-repair EnterConquest115Async sets N27[0]=1 for a genuine
// initial conquest entry. Current 56.7.15 reader 145512c20 uses that byte
// to initialize the special-dungeon mode 3, not the ordinary mode 0.
// Keep real N28/dungeon and all room/monster information unchanged.
func worldBossSceneEntry567(packets []gamewire.RaidPacket, rule *catalog.WorldBossRule, dungeon uint32) error {
	if _, _, _, ok := rule.Dungeon(dungeon); !ok {
		return fmt.Errorf("not an authored world boss dungeon")
	}
	selection, info := -1, -1
	for i, p := range packets {
		if p.Kind != 0 {
			continue
		}
		switch p.ID {
		case 27:
			if selection != -1 || len(p.Body) != 45 {
				return fmt.Errorf("invalid world boss selection extent")
			}
			selection = i
		case 28:
			if info != -1 || len(p.Body) != 49 || binary.LittleEndian.Uint32(p.Body) != dungeon || p.Body[4] != 0 {
				return fmt.Errorf("invalid world boss dungeon info")
			}
			info = i
		}
	}
	if selection < 0 || info <= selection || packets[selection].Body[0] != 0 || packets[selection].Body[1] != 0 || packets[selection].Body[2] != 0 {
		return fmt.Errorf("invalid world boss initial scene mode")
	}
	packets[selection].Body = bytes.Clone(packets[selection].Body)
	packets[selection].Body[0] = 1
	return nil
}
func (s *conquestSession) worldBossExitReceipt567(now time.Time, c conquestClient) *worldBossExitPoll567 {
	r := s.worldBossExit
	if r == nil || s.phase != conquestIdle || s.key != 0 || c.role == nil || c.town == nil || !c.town.Transient || r.course != c.course || r.owner != c.role.ID || c.town.Role.ID != r.owner || r.key != c.key || r.conn == "" || r.conn != c.connection || r.run == "" || !now.Before(r.until) || c.town.Position.Town != c.course.rule.Recruiting.Town || c.town.Position.Area != c.course.rule.Recruiting.Area {
		return nil
	}
	return r
}

func (s *conquestSession) replayWorldBossExitPoll(now time.Time, c conquestClient, p []byte) ([]gamewire.RaidPacket, bool) {
	r := s.worldBossExitReceipt567(now, c)
	if r == nil {
		return nil, false
	}
	digest := sha256.Sum256(p)
	if digest != r.digest {
		if r.terminalPollSeen {
			if digest != r.terminalPollDigest {
				return nil, false
			}
		} else {
			previous := r.priorPoll
			if len(previous) != 32 || len(p) != 32 || previous[0] != p[0] || !bytes.Equal(previous[21:], p[21:]) {
				return nil, false
			}
			old, e := gamewire.DecodeWorldBossDamage(previous)
			if e != nil {
				return nil, false
			}
			fresh, e := gamewire.DecodeWorldBossDamage(p)
			if e != nil {
				return nil, false
			}
			if r.scoreExpected {
				// Stage65 all-dead terminal Total catch-up: the authoritative
				// current damage and opaque field are unchanged; no new damage.
				if !bytes.Equal(previous[:13], p[:13]) || fresh.Current == 0 || fresh.Current != r.frozenDamage || fresh.Total <= old.Total || fresh.Total > r.frozenDamage {
					return nil, false
				}
			} else {
				// Native F12 C1736 while alive ends before the next 5s C2351
				// already queued by the client (stage65 218ms later). Accept
				// one narrowly timed monotone notification without crediting
				// its new damage. The returned gauge is already settled.
				if r.retreatUntil.IsZero() || !now.Before(r.retreatUntil) || fresh.Dungeon < old.Dungeon || fresh.Current < old.Current || fresh.Total < old.Total || fresh.Total > fresh.Current || fresh.Current > math.MaxInt64 || (fresh.Current == old.Current && fresh.Total == old.Total) {
					return nil, false
				}
			}
			r.terminalPollSeen, r.terminalPollDigest = true, digest
		}
	}
	if _, e := gamewire.DecodeWorldBossDamage(p); e != nil {
		return nil, false
	}
	r.pollReplayed = true
	return []gamewire.RaidPacket{{Kind: 0, ID: 2763, Body: bytes.Clone(r.gauge)}}, true
}

// Stage64 sends C2350 only after processing the failed phase/result and the
// final in-flight C2351. The authenticated contribution is already committed;
// this terminal notification has no authority to add damage or reopen results.
func (s *conquestSession) replayWorldBossExitScore567(now time.Time, c conquestClient, p []byte) bool {
	r := s.worldBossExitReceipt567(now, c)
	if r == nil || !r.scoreExpected || !r.pollReplayed || (len(p) != 56 && len(p) != 64) {
		return false
	}
	for _, b := range p[56:] {
		if b != 0 {
			return false
		}
	}
	score, e := gamewire.DecodeWorldBossScore(p)
	if e != nil || score == 0 {
		return false
	}
	digest := sha256.Sum256(p)
	if r.scoreSeen {
		return r.scoreDigest == digest
	}
	r.scoreSeen, r.scoreDigest = true, digest
	return true
}

func (s *conquestSession) worldBossView(now time.Time, c conquestClient, town bool) ([]gamewire.RaidPacket, error) {
	r := c.course.worldBoss
	rotation := r.ActiveRotation(now).Rotation
	week := catalog.WorldBossWeek(now)
	mode := s.worldBossMode
	// Before admission, use the actual selected route when available. In
	// particular a local midnight may have passed since the town login.
	if len(s.mazes) != 0 && s.stage >= 0 && s.stage < len(s.mazes) {
		if rot, selectedMode, _, ok := r.Dungeon(s.mazes[s.stage].ID); ok {
			rotation, mode = rot.Rotation, uint32(selectedMode)
		}
	} else if s.phase == conquestParty && len(s.party) != 0 {
		if req, err := gamewire.DecodeConquestParty(s.party); err == nil && req.Selection != 0 {
			if rot, selectedMode, _, ok := r.Dungeon(req.Selection); ok {
				rotation, mode = rot.Rotation, uint32(selectedMode)
			}
		}
	}
	if s.worldBossRun.ID != "" {
		rotation = s.worldBossRun.Rotation
		week = s.worldBossRun.Week
		mode = uint32(s.worldBossRun.Mode)
	}
	v, err := c.town.Store.WorldBossView(context.Background(), r, c.role.ID, week, rotation, int(mode))
	if err != nil {
		return nil, err
	}
	if s.worldBossRun.ID != "" && !s.worldBossRun.Verified && !s.worldBossRun.Practice && s.phase == conquestPlaying {
		if mode == 0 {
			v.Normal = min(uint64(math.MaxInt64), v.Normal+s.worldBossRun.Damage)
		} else {
			v.Challenge = min(uint64(math.MaxInt64), v.Challenge+s.worldBossRun.Damage)
		}
	}
	out := []gamewire.RaidPacket{{Kind: 0, ID: 2762, Body: gamewire.WorldBossMode(mode)}, {Kind: 0, ID: 2763, Body: gamewire.WorldBossGauge(uint32(rotation), v.Normal, uint32(rotation), v.Challenge)}}
	if town {
		out = append(out, gamewire.RaidPacket{Kind: 0, ID: 2767, Body: gamewire.WorldBossTownInfo(mode, v.NormalHealthResolved, v.ChallengeHealthResolved)})
	}
	return append(out, gamewire.RaidPacket{Kind: 0, ID: 2768, Body: gamewire.WorldBossRecord(mode, v.Best, v.Total, v.Score, v.Rank, v.Population, v.PendingRecord, v.PendingRankAward)}), nil
}
func (s *conquestSession) worldBossCommand(now time.Time, c conquestClient, id uint16, p []byte) ([]gamewire.RaidPacket, error) {
	switch id {
	case 2352:
		return nil, nil
	case 2353:
		if s.phase != conquestIdle && s.phase != conquestParty {
			return nil, fmt.Errorf("world boss mode locked for active run")
		}
		_, err := gamewire.DecodeWorldBossClaim(p)
		if err != nil {
			return nil, err
		}
		if _, err = c.town.Store.DeliverWorldBossRoleMail(context.Background(), c.course.worldBoss, c.role.ID, now); err != nil {
			return nil, err
		}
		// The native S2353 success clears the pending modal latch. Send
		// the authoritative claim state first, and ACK last, never re-arm
		// that latch with an already mailed historical record.
		out, err := s.worldBossView(now, c, true)
		if err != nil {
			return nil, err
		}
		return append(out, gamewire.RaidPacket{Kind: 1, ID: 2353, Body: []byte{1}}), nil
	case 2350, 2351:
		if id == 2351 {
			if out, ok := s.replayWorldBossExitPoll(now, c, p); ok {
				return out, nil
			}
		}
		if id == 2350 && s.replayWorldBossExitScore567(now, c, p) {
			return nil, nil
		}
		if !s.authenticWorldBossScene(c) {
			return nil, fmt.Errorf("world boss endpoint outside active authentic room")
		}
		if id == 2350 {
			if s.phase == conquestRewarded && s.worldBossRun.Verified {
				return s.result, nil
			}
			if s.phase != conquestPlaying {
				return nil, fmt.Errorf("world boss no active contest")
			}
			score, err := gamewire.DecodeWorldBossScore(p)
			if err != nil {
				return nil, err
			}
			if s.scene.PlayerDead() {
				if score == 0 {
					return nil, fmt.Errorf("invalid dead world boss endpoint")
				}
				return s.endWorldBossContribution(now, c, 0)
			}
			return s.finishWorldBoss(now, c, score)
		}
		sync, err := gamewire.DecodeWorldBossDamage(p)
		if err != nil {
			return nil, err
		}
		// The native client polls C2351 until the result is dismissed,
		// even after the timer has already finalized a verified run.
		if s.phase == conquestRewarded && s.worldBossRun.Verified {
			views, e := s.worldBossView(now, c, false)
			if e != nil {
				return nil, e
			}
			s.worldBossLastPoll, s.worldBossHasPoll, s.worldBossLastPollBody = sha256.Sum256(p), true, bytes.Clone(p)
			return []gamewire.RaidPacket{views[1]}, nil
		}
		if s.phase != conquestPlaying {
			return nil, fmt.Errorf("world boss no active contest")
		}
		// The real client keeps sending damage telemetry while waiting for
		// revival (stage58 seq301/303). Return its frozen gauge, but never
		// attribute new damage to a dead player or emit an admission error.
		if s.scene.PlayerDead() {
			views, e := s.worldBossView(now, c, false)
			if e != nil {
				return nil, e
			}
			s.worldBossLastPoll, s.worldBossHasPoll, s.worldBossLastPollBody = sha256.Sum256(p), true, bytes.Clone(p)
			return []gamewire.RaidPacket{views[1]}, nil
		}
		// C2351's legacy "Dungeon" field is not the actual dungeon ID in
		// 56.7.15 captures (it contains changing small values). As in the
		// self-repair implementation, bind the damage observation to the
		// authenticated server scene, never that untrusted client field.
		s.worldBossRun, err = c.town.Store.ObserveWorldBossDamage(context.Background(), s.run, s.owner, c.connection, s.scene.Dungeon.ID, s.scene.Room.ID, sync.Current, sync.Total, now)
		if err != nil {
			return nil, err
		}
		views, err := s.worldBossView(now, c, false)
		if err != nil {
			return nil, err
		}
		s.worldBossLastPoll, s.worldBossHasPoll, s.worldBossLastPollBody = sha256.Sum256(p), true, bytes.Clone(p)
		return []gamewire.RaidPacket{views[1]}, nil
	}
	return nil, fmt.Errorf("unsupported world boss command")
}
func (s *conquestSession) authenticWorldBossScene(c conquestClient) bool {
	if c.course == nil || c.course.worldBoss == nil || c.role == nil || s.scene == nil || !s.paid || s.owner != c.role.ID || s.worldBossRun.ID == "" || !s.scene.Loaded || s.scene.Dungeon.ID != s.worldBossRun.Dungeon || s.scene.Room.ID != s.worldBossRun.ClearMap {
		return false
	}
	for _, m := range s.worldBossRun.Members {
		if m.Role == c.role.ID && m.Connection == c.connection {
			return true
		}
	}
	return false
}

// Finishing a real contest by retreat/all-dead timeout is contribution-only.
// No fake C2350, no boss kill or ranking prize, and no score if no combat
// damage was previously observed in the authenticated scene.
// Automatic all-dead expiry is a failed battle even when genuine contribution
// earns a weekly reward. The native N2764 phase 5 / outcome 2 must precede
// result/exit, independently of the contribution settlement's stored state.
func (s *conquestSession) worldBossWipeState567(now time.Time, c conquestClient, cmd uint16) []gamewire.RaidPacket {
	if cmd != 0 || s.phase != conquestPlaying || !s.authenticWorldBossScene(c) || !s.scene.PlayerDead() {
		return nil
	}
	defeat := s.sceneDefeat()
	if (defeat.IsZero() || now.Before(defeat)) && (s.deadline.IsZero() || now.Before(s.deadline)) {
		return nil
	}
	s.view.Outcome = 2
	elapsed := max(0, now.Sub(s.worldBossRun.Ready)/time.Second)
	s.view.TimeMS = uint32(elapsed) * 1000
	s.view.CoinsUsed = s.coinsBefore + uint32(s.scene.RaidCoinsUsed())
	return []gamewire.RaidPacket{{Kind: 0, ID: 2764, Body: gamewire.WorldBossState(5, 2, int64(elapsed), s.view.CoinsUsed)}}
}

func (s *conquestSession) endWorldBossContribution(now time.Time, c conquestClient, cmd uint16) ([]gamewire.RaidPacket, error) {
	if !s.authenticWorldBossScene(c) || s.phase != conquestPlaying || s.worldBossRun.Damage == 0 || now.Before(s.worldBossRun.Ready.Add(time.Second)) {
		failure := s.worldBossWipeState567(now, c, cmd)
		left, e := s.leaveWorldBoss(now, c, cmd)
		return append(failure, left...), e
	}
	run, e := c.town.Store.EndWorldBossContribution(context.Background(), c.course.worldBoss, s.run, s.owner, c.connection, s.scene.Room.ID, now)
	if e != nil {
		return nil, e
	}
	s.worldBossRun = run
	if _, e = c.town.Store.DeliverWorldBossRoleMail(context.Background(), c.course.worldBoss, s.owner, now); e != nil {
		return nil, e
	}
	failure := s.worldBossWipeState567(now, c, cmd)
	elapsed := uint32(max(1, run.Completed.Sub(run.Ready)/time.Second))
	s.phase = conquestRewarded
	s.view.TimeMS = elapsed * 1000
	views, e := s.worldBossView(now, c, false)
	if e != nil {
		return nil, e
	}
	out := append([]gamewire.RaidPacket{{Kind: 0, ID: 2766, Body: gamewire.WorldBossResult(run.Damage, run.Dungeon, elapsed)}}, views[1:]...)
	left, e := s.leaveWorldBoss(now, c, cmd)
	if e != nil {
		return nil, e
	}
	return append(append(failure, out...), left...), nil
}

// Refresh the health/record claim state after the actual return-to-town
// packet sequence, rather than leaving the prior depleted gauge actionable.
func (s *conquestSession) leaveWorldBoss(now time.Time, c conquestClient, cmd uint16) ([]gamewire.RaidPacket, error) {
	var receipt *worldBossExitPoll567
	if s.worldBossHasPoll && s.authenticWorldBossScene(c) && c.connection != "" {
		receipt = &worldBossExitPoll567{course: c.course, owner: s.owner, key: s.key, conn: c.connection, run: s.worldBossRun.ID, until: now.Add(5 * time.Second), digest: s.worldBossLastPoll, priorPoll: bytes.Clone(s.worldBossLastPollBody), frozenDamage: s.worldBossRun.Damage, scoreExpected: cmd == 0 && s.phase == conquestRewarded && s.view.Outcome == 2 && s.scene.PlayerDead() && s.worldBossRun.Verified && s.worldBossRun.ContributionOnly}
	}
	if receipt != nil && cmd == 1736 && s.phase == conquestRewarded && !s.scene.PlayerDead() && s.worldBossRun.Verified && s.worldBossRun.ContributionOnly {
		receipt.retreatUntil = now.Add(500 * time.Millisecond)
	}
	out := s.leave(c, cmd)
	v, e := s.worldBossView(now, c, true)
	if e != nil {
		return nil, e
	}
	if receipt != nil {
		receipt.gauge = bytes.Clone(v[1].Body)
		s.worldBossExit = receipt
	}
	return append(out, v...), nil
}
func (s *conquestSession) worldBossRevived(now time.Time, c conquestClient) ([]gamewire.RaidPacket, error) {
	if c.course == nil || c.course.worldBoss == nil || s.scene == nil || s.phase != conquestPlaying || s.scene.PlayerDead() {
		return nil, fmt.Errorf("world boss revive outside active scene")
	}
	r, e := c.town.Store.ObserveWorldBossRevival(context.Background(), c.course.worldBoss, s.run, s.owner, c.connection, s.scene.Dungeon.ID, s.scene.Room.ID, s.coinsBefore+uint32(s.scene.RaidCoinsUsed()), now)
	if e != nil {
		return nil, e
	}
	s.worldBossRun = r
	s.deadline = r.Deadline
	return s.board(now)
}
func (s *conquestSession) finishWorldBoss(now time.Time, c conquestClient, score uint64) ([]gamewire.RaidPacket, error) {
	if s.scene == nil || !s.scene.Loaded || s.scene.PlayerDead() || s.scene.Room.ID != s.worldBossRun.ClearMap {
		return nil, fmt.Errorf("world boss incomplete contest")
	}
	run, err := c.town.Store.CompleteWorldBoss(context.Background(), c.course.worldBoss, s.run, s.owner, c.connection, s.scene.Room.ID, score, now)
	if err != nil {
		return nil, err
	}
	s.worldBossRun = run
	if _, err = c.town.Store.DeliverWorldBossRoleMail(context.Background(), c.course.worldBoss, s.owner, now); err != nil {
		return nil, err
	}
	elapsed := uint32(max(1, run.Completed.Sub(run.Ready)/time.Second))
	s.scene.RaidRoomCleared = true
	s.phase, s.nextAt, s.stageDeadline = conquestRewarded, time.Time{}, time.Time{}
	s.view.TimeMS = elapsed * 1000
	views, err := s.worldBossView(now, c, false)
	if err != nil {
		return nil, err
	}
	s.result = append([]gamewire.RaidPacket{{Kind: 0, ID: 2766, Body: gamewire.WorldBossResult(run.Damage, run.Dungeon, elapsed)}}, views[1:]...)
	return s.withBoard(now, s.result...)
}
func openWorldBossPrize(r *catalog.WorldBossRule, store *characters.Store, role int64, slot uint16, template, count uint32, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	if !boosterBatchAllowed567(template, count, permits) || !r.IsPrizeBox(template) {
		return characters.Item{}, nil, fmt.Errorf("invalid world boss prize use")
	}
	var rewards []characters.BoosterReward
	for _, batchPart := range boosterBatchChunks567(count, permits) {
		for i := uint32(0); i < batchPart; i++ {
			roll, err := r.RollPrizeBox(template, nil)
			if err != nil {
				return characters.Item{}, nil, err
			}
			for _, v := range roll {
				def, ok := r.BoxItems[v.Item]
				if !ok {
					return characters.Item{}, nil, fmt.Errorf("missing actual prize reward")
				}
				lo, hi, ok := characters.StackableSlotRange(def.Kind)
				if !ok {
					return characters.Item{}, nil, fmt.Errorf("invalid prize bag page")
				}
				rewards = append(rewards, characters.BoosterReward{Template: v.Item, Count: v.Count, Stackable: true, StackLimit: def.StackLimit, SlotMin: lo, SlotMax: hi})
			}
		}
	}
	return store.UseBooster(context.Background(), characters.BoosterUse{Batch: boosterBatchPermit567(permits), Role: role, Slot: slot, Template: template, Count: count, Origin: fmt.Sprintf("worldboss-prize:%d:%d", role, time.Now().UnixNano()), Rewards: rewards})
}
