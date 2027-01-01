package main

import (
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
	"dnflocal/internal/world"
)

type legionReplay struct {
	t                   *testing.T
	rule                catalog.LegionSolo
	all                 map[uint16]catalog.LegionSolo
	pool                []catalog.RaidReward
	town                *world.Session
	recovery            legionRecovery
	l                   legionSession
	run                 soloRun
	now                 time.Time
	ops                 legionOps
	debits, settlements int
}

func replayLegion(t *testing.T, rule catalog.LegionSolo, mode byte) *legionReplay {
	t.Helper()
	store, role := soloStore(t)
	x := &legionReplay{t: t, rule: rule, all: map[uint16]catalog.LegionSolo{rule.Content: rule},
		town: &world.Session{Store: store, Role: role, Transient: true, Position: characters.Position{Town: rule.Town, Area: rule.CampArea}},
		now:  time.Date(2026, 12, 29, 1, 2, 3, 4, time.UTC), l: legionSession{server: 2, channel: 72}}
	x.ops = legionOps{
		gate: func() bool { return true },
		enter: func(r catalog.LegionSolo, d catalog.Dungeon, first bool) ([]gamewire.RaidPacket, error) {
			if first {
				x.debits++
				if _, err := x.run.pay(x.now, x.town, &role, r.Content, r.Fatigue, nil, r.EntryLimit, x.recovery.admission()); err != nil {
					return nil, err
				}
			}
			if x.run.key == "" || d.ID != x.l.view.Stages[x.l.view.Phase].Dungeon {
				t.Fatal("mismatched map")
			}
			x.run.stage = int(x.l.view.Phase)
			x.run.encounter++
			return nil, nil
		},
		camp: func() []gamewire.RaidPacket { return nil },
		exit: func() []gamewire.RaidPacket { x.run = soloRun{}; return nil },
		settle: func(r catalog.LegionSolo) (bool, error) {
			x.settlements++
			if len(x.pool) == 0 {
				return false, nil
			}
			return x.run.settle(x.now, x.town, r.Content, r.Limit, r.RewardPool(x.pool), false)
		},
	}
	x.send(12, legionPartyRequest(mode))
	x.send(2043, legionReq(8, int32(rule.Content), 0))
	x.now = x.l.readyAt
	x.send(0, nil)
	return x
}

func (x *legionReplay) send(id uint16, b []byte) []gamewire.RaidPacket {
	x.t.Helper()
	out, err := x.recovery.handle(x.now, x.all, x.town.Role, x.town, id, b, x.ops, &x.l, &x.run, 91, "cn")
	if err != nil {
		x.t.Fatalf("C%d at phase %d: %v", id, x.l.view.Phase, err)
	}
	return out
}

func (x *legionReplay) reconnect(delay time.Duration, want bool) {
	x.t.Helper()
	key := x.run.key
	if err := x.recovery.disconnect(x.now); err != nil {
		x.t.Fatal(err)
	}
	x.l, x.run = legionSession{server: 2, channel: 72}, soloRun{}
	x.town.Position.Area = x.rule.CampArea
	x.now = x.now.Add(delay)
	out, err := x.recovery.restore(x.now, x.all, x.town.Role, x.town, &x.l, &x.run, 91, "cn")
	if err != nil {
		x.t.Fatal(err)
	}
	if !want {
		if x.l.paid || x.run.key != "" || x.recovery.admission() != nil {
			x.t.Fatal("restored a stale run")
		}
		return
	}
	if len(out) < 3 || out[0].ID != 9 || x.l.inScene || !x.l.paid || x.run.key != key || x.run.owner != x.town.Role.ID || x.town.Position.Area != x.rule.Area {
		x.t.Fatalf("failed to restore paid lobby: key=%q, paid=%t, packets=%d", x.run.key, x.l.paid, len(out))
	}
}

func TestLegionResumeClockAndRetirement(t *testing.T) {
	rule := catalog.LegionSolo{Content: 105, Town: 198, Area: 2, CampArea: 1, DisconnectSeconds: 300, RetryLimit: 1,
		Fatigue: 8, EntryLimit: 1, Timeouts: []uint32{60, 0, 0}, Maps: []catalog.Dungeon{{ID: 1}, {ID: 2}, {ID: 3}}}
	req := legionReq(16, 105, 0)
	t.Run("committed before first map and C12 fallback", func(t *testing.T) {
		x := replayLegion(t, rule, 25)
		ops := x.ops
		ops.enter = func(rule catalog.LegionSolo, d catalog.Dungeon, first bool) ([]gamewire.RaidPacket, error) {
			if _, err := x.ops.enter(rule, d, first); err != nil {
				t.Fatal(err)
			}
			return nil, fmt.Errorf("simulated failure after payment")
		}
		if _, err := x.recovery.handle(x.now, x.all, x.town.Role, x.town, 2045, req, ops, &x.l, &x.run, 91, "cn"); err == nil {
			t.Fatal("expected interruption")
		}
		key := x.run.key
		x.l, x.run = legionSession{server: 2, channel: 72}, soloRun{}
		x.now = x.now.Add(10 * time.Second)
		out := x.send(12, legionPartyRequest(25))
		if !x.l.paid || x.run.key != key || x.l.step != legionReady || out[len(out)-1].Kind != 1 || out[len(out)-1].ID != 12 {
			t.Fatal("C12 failed to resume the initial commit")
		}
		x.send(2045, req)
		if x.debits != 1 || x.town.Role.FatigueUsed != 8 {
			t.Fatal("charged a second time")
		}
	})
	t.Run("stale socket and incompatible map", func(t *testing.T) {
		x := replayLegion(t, rule, 25)
		x.send(2045, req)
		x.now = x.now.Add(4 * time.Minute)
		if err := x.recovery.heartbeat(x.now); err != nil {
			t.Fatal(err)
		}
		saved := x.recovery
		x.recovery = legionRecovery{}
		x.l, x.run = legionSession{server: 2, channel: 72}, soloRun{}
		x.now = x.now.Add(2 * time.Minute)
		bad := rule
		bad.Maps = []catalog.Dungeon{{ID: 888}, {ID: 2}, {ID: 3}}
		if out, err := x.recovery.restore(x.now, map[uint16]catalog.LegionSolo{105: bad}, x.town.Role, x.town, &x.l, &x.run, 91, "cn"); err == nil || out != nil || x.l.key != 0 || x.run.key != "" {
			t.Fatal("changed map unlocked a checkpoint")
		}
		if _, err := x.recovery.restore(x.now, x.all, x.town.Role, x.town, &x.l, &x.run, 91, "cn"); err != nil || !x.l.paid || !x.l.retryPending {
			t.Fatal("failed to restore after a heartbeat", err)
		}
		if err := saved.disconnect(x.now); err == nil {
			t.Fatal("stale disconnect replaced recovered checkpoint")
		}
		x.reconnect(time.Second, true)
		if x.l.view.Retries != 1 || x.debits != 1 {
			t.Fatal("incorrect timeout or debits")
		}
	})
	t.Run("paid reentry and exhausted retries", func(t *testing.T) {
		x := replayLegion(t, rule, 25)
		x.send(2045, req)
		entered, until := x.l.enteredAt, x.l.readyAt
		x.now = x.now.Add(15 * time.Second)
		x.reconnect(10*time.Second, true)
		x.reconnect(10*time.Second, true)
		x.send(2043, legionReq(8, 105, 0))
		x.send(2045, req)
		if !x.l.enteredAt.Equal(entered) || !x.l.readyAt.Equal(until) || x.l.view.Retries != 0 || x.run.encounter != 2 || x.debits != 1 {
			t.Fatal("reentry restarted the battle clock or spent a retry")
		}
		x.now = until.Add(-time.Second)
		x.reconnect(time.Second, true)
		if !x.l.retryPending || x.l.view.Retries != 1 || !x.l.readyAt.IsZero() {
			t.Fatal("missed offline timeout")
		}
		x.reconnect(time.Second, true)
		if !x.l.retryPending || x.l.view.Retries != 1 {
			t.Fatal("discarded previous retreat")
		}
		x.send(2045, req)
		x.send(42, nil)
		x.reconnect(time.Second, false)
		if x.debits != 1 || x.town.Role.FatigueUsed != 8 || x.settlements != 0 {
			t.Fatal("incorrect billing")
		}
	})
	for _, closeID := range []uint16{13, 2044, 0} {
		t.Run(fmt.Sprint("retire-", closeID), func(t *testing.T) {
			x := replayLegion(t, rule, 25)
			x.send(2045, req)
			delay := 300 * time.Second
			if closeID != 0 {
				x.reconnect(time.Second, true)
				var b []byte
				if closeID == 2044 {
					b = legionReq(16, 105, 0)
				}
				x.send(closeID, b)
				delay = time.Second
			}
			x.reconnect(delay, false)
		})
	}
	t.Run("no weekly reward left", func(t *testing.T) {
		x := replayLegion(t, rule, 25)
		for i := 0; i < 3; i++ {
			x.send(2045, legionReq(16, 105, int32(i)))
			x.send(39, nil)
		}
		if x.settlements != 1 {
			t.Fatal("no settlement")
		}
		x.reconnect(time.Second, false)
	})
}

func TestLegionResumeAllRoutes(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		t.Skip("set DNF_TEST_SCRIPT_CACHE")
	}
	archive, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	all, err := catalog.ImportLegionSolo(archive)
	if err != nil {
		t.Fatal(err)
	}
	pools, err := catalog.ImportLegionRewards(archive, all)
	if err != nil {
		t.Fatal(err)
	}
	for content, mode := range map[uint16]byte{101: 11, 102: 13, 103: 16, 104: 24, 105: 25, 106: 34, 107: 38} {
		for difficulty := byte(0); difficulty < 3; difficulty++ {
			if content < 106 && difficulty > 0 {
				continue
			}
			rule := all[content]
			t.Run(fmt.Sprintf("%d-%d", content, difficulty), func(t *testing.T) {
				if rule.DisconnectSeconds != 300 {
					t.Fatal("wrong disconnect duration", rule.DisconnectSeconds)
				}
				x := replayLegion(t, rule, mode)
				x.pool = pools[content]
				for phase := int32(0); phase <= x.l.last; phase++ {
					if content == 107 && difficulty > 0 && phase == 2 {
						if !x.l.awaitingApocalypseGate() {
							t.Fatal("lost earned gate on reconnect")
						}
						x.send(2062, legionReq(48, int32(x.l.view.Stages[phase].Dungeon), 0))
					}
					if x.l.view.Phase != phase {
						t.Fatalf("expected phase %d, got %d", phase, x.l.view.Phase)
					}
					if x.l.step == legionWaiting {
						id, size := gamewire.LegionSelectionOpcode(content), 8
						if id == 2047 || id >= 2291 {
							size = 16
						}
						choice := int32(difficulty)
						if len(x.l.view.Offers) != 0 {
							choice = int32(x.l.view.Offers[0].ID)
						}
						b := legionReq(size, 2, choice)
						if id == 2291 {
							b[6] = 1
						}
						if id == 2355 {
							b[6] = 107
						}
						x.send(id, b)
					}
					req := legionReq(16, int32(content), phase)
					x.send(2045, req)
					v := x.l.view
					x.reconnect(time.Second, true)
					if !reflect.DeepEqual(v, x.l.view) || x.l.step != legionReady {
						t.Fatal("lost order, cards, role or difficulty")
					}
					x.send(2045, req)
					if content == 107 && phase == 0 {
						x.send(2356, legionReq(16, 1, 107))
						if x.l.view.Phase != 0 || x.l.view.Role != 1 {
							t.Fatal("selected duty advanced navigation")
						}
						x.reconnect(time.Second, true)
						if x.l.view.Phase != 0 || x.l.view.Role != 1 {
							t.Fatal("lost selection on navigation reconnect")
						}
						x.send(2045, req)
						x.send(39, nil)
					} else {
						x.send(39, nil)
					}
					if x.l.last == phase {
						break
					}
					awards := x.l.awards
					x.reconnect(time.Second, true)
					if !reflect.DeepEqual(awards, x.l.awards) {
						t.Fatal("previous operation awards lost or rerolled")
					}
				}
				x.send(39, nil)
				x.reconnect(time.Second, false)
				if x.debits != 1 || x.settlements != 1 {
					t.Fatal("unexpected debits or settlements", x.debits, x.settlements)
				}
				week := soloWeek(x.now, content)
				if n, e := x.town.Store.LegionEntryCount(t.Context(), x.town.Role.ID, content, week); e != nil || n != 1 {
					t.Fatal(n, e)
				}
				if n, e := x.town.Store.SoloRewardCount(t.Context(), x.town.Role.ID, content, week); e != nil || n != 1 {
					t.Fatal(n, e)
				}
			})
		}
	}
}
