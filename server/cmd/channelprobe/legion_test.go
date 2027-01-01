package main

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
	"dnflocal/internal/tutorial"
	"dnflocal/internal/world"
)

func legionPartyRequest(mode byte) []byte {
	p := make([]byte, 48)
	p[2] = 3
	copy(p[6:], "214")
	p[9], p[18] = 4, mode
	return p
}

func legionReq(size int, first, second int32) []byte {
	p := make([]byte, size)
	binary.LittleEndian.PutUint32(p[1:], uint32(first))
	binary.LittleEndian.PutUint16(p[5:], uint16(second))
	return p
}

func TestLegionSoloRoutes(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		t.Skip("set DNF_TEST_SCRIPT_CACHE")
	}
	a, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	all, err := catalog.ImportLegionSolo(a)
	if err != nil {
		t.Fatal(err)
	}
	pools, err := catalog.ImportLegionRewards(a, all)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("Venus fourth-stage exit", func(t *testing.T) {
		rule := all[106]
		role := characters.Role{ID: 2, Level: 115, Fame: 120760}
		town := &world.Session{Role: role, Transient: true, Position: characters.Position{Town: rule.Town}}
		now := time.Now()
		for _, step := range []legionStep{legionReady, legionFighting} {
			l := legionSession{key: gamewire.RaidKey(2, 0, 0), content: 106, step: step, inScene: true, paid: true, last: 3, previousClear: 13 * time.Second}
			l.view = gamewire.LegionState{Content: 106, Choice: 2, Phase: 3, Status: 2, Stages: []gamewire.LegionStage{{Status: 1}, {Status: 1}, {}, {}}}
			count := 0
			ops := legionOps{settle: func(r catalog.LegionSolo) (bool, error) {
				if !l.venusExpertExit(r) || r.RewardPool(pools[106])[0].Recipe != 10404658 {
					t.Fatal("wrong Venus early payout")
				}
				count++
				return true, nil
			}}
			if _, err := l.handle(now, all, role, town, 2294, nil, ops); err == nil || count != 0 {
				t.Fatal("unearned early exit")
			}
			l.view.Stages[2].Status = 1
			out, err := l.handle(now, all, role, town, 2294, nil, ops)
			if err != nil || l.view.Phase != 2 || l.view.Choice != 1 || l.step != legionCleared || out[len(out)-1].ID != 2294 || out[len(out)-2].Body[81] != 1 || binary.LittleEndian.Uint64(out[0].Body[8400:]) != 13000 {
				t.Fatalf("early exit result: %v", err)
			}
			if _, err = l.handle(now, all, role, town, 2294, nil, ops); err != nil || count != 1 {
				t.Fatal("replayed early exit", err, count)
			}
		}
	})
	for _, test := range []struct {
		content      uint16
		mode, choice byte
		stages       int
	}{
		{101, 11, 0, 4}, {101, 11, 1, 4}, {101, 11, 2, 4},
		{102, 13, 0, 3}, {102, 13, 1, 3}, {102, 13, 2, 3}, {102, 13, 3, 3},
		{103, 16, 0, 3}, {103, 16, 1, 3}, {103, 16, 2, 3}, {103, 16, 3, 3},
		{104, 24, 0, 3}, {104, 24, 1, 3}, {104, 24, 2, 3}, {105, 25, 0, 3},
		{106, 34, 0, 3}, {106, 34, 1, 3}, {106, 34, 2, 4},
		{107, 38, 0, 4}, {107, 38, 1, 6}, {107, 38, 2, 6},
	} {
		rule, mode := all[test.content], test.mode
		t.Run(fmt.Sprintf("%s/%d", rule.Name, test.choice), func(t *testing.T) {
			difficulty := test.choice
			if test.content < 106 {
				difficulty = 0
			}
			store, role := soloStore(t)
			town := &world.Session{Store: store, Role: role, Transient: true, Position: characters.Position{Town: rule.Town, Area: rule.CampArea}}
			var run soloRun
			now := time.Date(2026, 12, 29, 15, 0, 0, 0, time.FixedZone("CN", 8*3600))
			wantHP := byte(1)
			if test.content == 106 && difficulty == 1 {
				wantHP = 10
			} else if test.content == 107 {
				wantHP = 4
			}
			l := legionSession{server: 2, channel: 72}
			var scene *tutorial.Session
			var entered []uint32
			var retryDungeon uint32
			var paid, settled, exits int
			if rule.RetryLimit != -1 {
				t.Fatalf("unexpected retry limit %d", rule.RetryLimit)
			}
			rejectFirst := rule.Content >= 106 && difficulty == 2
			ops := legionOps{
				gate: func() bool {
					if !scene.Loaded || scene.Dungeon.ID != 100005112 || scene.Room.ID != 100016816 {
						return false
					}
					return !scene.RaidRoomCleared
				},
				enter: func(r catalog.LegionSolo, d catalog.Dungeon, first bool) ([]gamewire.RaidPacket, error) {
					if first {
						if rejectFirst {
							rejectFirst = false
							return nil, entryDenied("疲劳不足。")
						}
						if _, err := run.pay(now, town, &role, r.Content, r.Fatigue, nil, r.EntryLimit); err != nil {
							t.Fatal(err)
						}
						paid++
					}
					if r.Content != rule.Content || r.Difficulty != difficulty {
						t.Fatal("misrouted entry")
					}
					if retryDungeon != 0 {
						if first || d.ID != retryDungeon || scene != nil {
							t.Fatal("retry must reopen the failed dungeon from camp without charging")
						}
						retryDungeon = 0
					} else {
						if slices.Contains(entered, d.ID) {
							t.Fatal("duplicated entry")
						}
						entered = append(entered, d.ID)
					}
					m := raidSession{roster: gamewire.RaidRoster{Actor: uint16(role.ID)}}
					var out []gamewire.RaidPacket
					var err error
					scene, out, err = m.scene(d, town.Position)
					if err == nil {
						l.configureLife(scene, r, &run)
						if scene.LegionHPMultiplier() != wantHP {
							t.Fatalf("stage %d HP multiplier %d, want %d", l.view.Phase, scene.LegionHPMultiplier(), wantHP)
						}
						scene.Store = store
					}
					return out, err
				},
				settle: func(r catalog.LegionSolo) (bool, error) {
					if !scene.RaidRoomCleared || l.view.Phase != l.last {
						t.Fatal("unearned settlement")
					}
					pool := r.RewardPool(pools[r.Content])
					if r.Difficulty != difficulty || len(pool) == 0 || pool[0].Recipe != r.Reward {
						t.Fatal("incorrect difficulty reward")
					}
					if r.Content <= 104 && len(r.OperationAwards) != test.stages {
						t.Fatalf("operation rewards %d, want %d", len(r.OperationAwards), test.stages)
					}
					settled++
					return run.settle(now, town, r.Content, r.Limit, pool, true)
				},
				result: func() []characters.MailAttachment {
					return run.result
				},
				camp: func() []gamewire.RaidPacket {
					out := exitSolo(scene, town, false)
					scene = nil
					return out
				},
				exit: func() []gamewire.RaidPacket { exits++; scene = nil; return nil },
			}
			send := func(id uint16, p []byte) []gamewire.RaidPacket {
				t.Helper()
				if id != 0 && id != 39 && !l.handles(id) {
					t.Fatalf("missing dispatch C%d", id)
				}
				out, e := l.handle(now, all, role, town, id, p, ops)
				if e != nil {
					t.Fatalf("phase %d C%d: %v", l.view.Phase, id, e)
				}
				return out
			}
			content := int32(rule.Content)
			create := legionPartyRequest(mode)
			if test.content == 107 {
				binary.LittleEndian.PutUint32(create[9+30:], 300)
			}
			send(12, create)
			if town.Position.Area != rule.Area || l.content != rule.Content {
				t.Fatal("wrong waiting area")
			}
			start := send(2043, legionReq(8, content, 0))
			if start[0].ID != 2043 || l.step != legionCountdown {
				t.Fatal("no countdown")
			}
			now = l.readyAt
			send(0, nil)
			for phase := int32(0); phase <= l.last; phase++ {
				gate := content == 107 && phase == 2 && difficulty > 0
				if gate {
					if !l.awaitingApocalypseGate() || l.view.Role == 0 {
						t.Fatal("not waiting at the first Apocalypse gate")
					}
					invalid := []int{1}
					if difficulty == 1 {
						invalid = append(invalid, 5)
					}
					for _, skip := range invalid {
						if _, err := l.handle(now, all, role, town, 2062, legionReq(48, int32(l.view.Stages[skip].Dungeon), 0), ops); err == nil || !l.awaitingApocalypseGate() || len(entered) != 2 || settled != 0 {
							t.Fatalf("permitted unverified gate %d", skip)
						}
					}
					// An elapsed timer may not silently choose the next room.
					now = now.Add(6 * time.Second)
					send(0, nil)
					if !l.awaitingApocalypseGate() || len(entered) != 2 {
						t.Fatal("auto-picked an Apocalypse gate")
					}
				} else if l.view.Phase != phase {
					t.Fatalf("did not advance to %d", phase)
				}
				if l.step == legionWaiting {
					id, size := gamewire.LegionSelectionOpcode(rule.Content), 8
					if id == 2047 || id >= 2291 {
						size = 16
					}
					open, choose := legionReq(size, 1, -1), legionReq(size, 2, int32(difficulty))
					if len(l.view.Offers) > 0 {
						choose = legionReq(size, 2, int32(l.view.Offers[min(int(test.choice), len(l.view.Offers)-1)].ID))
					}
					if id == 2291 {
						open[6], choose[6] = 1, 1
					}
					if id == 2355 {
						binary.LittleEndian.PutUint32(open[6:], 107)
						binary.LittleEndian.PutUint32(choose[6:], 107)
					}
					send(id, open)
					if difficulty == 1 {
						// Auto-selection must not lock in normal when the user
						// confirms a different difficulty before entering.
						now = l.readyAt
						send(0, nil)
						if l.view.Choice != 0 || l.step != legionReady {
							t.Fatal("timed selection not ready")
						}
						if id == 2291 {
							choose[6] = 10
						}
					}
					if difficulty == 2 {
						// 214, play-solo-20261229-105145-990.
						sample := map[uint16]string{
							2291: "00020000000201000000000000000000",
							2355: "ff02000000026b000000000000000000",
						}
						choose, err = hex.DecodeString(sample[id])
						if err != nil {
							t.Fatal(err)
						}
						now = now.Add(31 * time.Second)
						send(0, nil)
					}
					confirmed := send(id, choose)
					if rejectFirst {
						if _, e := l.handle(now, all, role, town, 2045, legionReq(16, content, 0), ops); e == nil || l.paid || role.FatigueUsed != 0 || l.inScene || l.step != legionReady {
							t.Fatal("failed admission already charged")
						}
						reselect := slices.Clone(open)
						reselect[1] = 4
						send(id, reselect)
						invalid := slices.Clone(choose)
						invalid[5] = 3
						if _, e := l.handle(now, all, role, town, id, invalid, ops); e == nil || l.paid || l.step != legionSelecting {
							t.Fatal("accepted out-of-range difficulty")
						}
						if id == 2291 {
							invalid[5], invalid[6] = 2, 11
							if _, e := l.handle(now, all, role, town, id, invalid, ops); e == nil || l.paid || l.step != legionSelecting {
								t.Fatal("accepted out-of-range Venus multiplier")
							}
						}
						confirmed = send(id, choose)
					}
					if id == 2291 && (confirmed[0].Body[2] != difficulty || confirmed[0].Body[85] != choose[6] ||
						confirmed[1].Body[5] != difficulty || confirmed[1].Body[15] != choose[6]) {
						t.Fatal("Venus selection mismatch")
					}
					if id == 2355 && (confirmed[0].Body[4] != difficulty || confirmed[1].Body[7] != difficulty) {
						t.Fatal("Apocalypse selection mismatch")
					}
				}
				req := legionReq(16, content, phase)
				var room []gamewire.RaidPacket
				if phase > 0 && content >= 104 {
					if content == 106 && phase == 1 {
						// The observed C2062 arrived 20 seconds after the first Venus kill.
						now = now.Add(20 * time.Second)
						send(0, nil)
						if len(entered) != 1 || l.step != legionReady || !scene.RaidRoomCleared {
							t.Fatal("Venus started the second fight before the client crossed")
						}
					}
					cross := legionReq(48, int32(l.view.Stages[phase].Dungeon), 0)
					room = send(2062, cross)
					ack := send(2062, cross)
					if ack[len(ack)-1].ID != 2062 || l.view.Phase != phase || len(entered) != int(phase+1) {
						t.Fatal("failed gate or replay")
					}
				} else {
					room = send(2045, req)
				}
				if len(room) < 7 || room[2].ID != 27 || room[2].Body[0] != 1 || room[3].ID != start[1].ID || room[4].ID != 28 || room[5].ID != 29 {
					t.Fatalf("wrong entry sequence for phase %d", phase)
				}
				send(2045, req)
				if phase == 0 && difficulty > 0 {
					switchMode := legionReq(16, 2, 0)
					if content == 106 {
						switchMode[6] = 1
					} else {
						switchMode[6] = 107
					}
					if _, err := l.handle(now, all, role, town, gamewire.LegionSelectionOpcode(rule.Content), switchMode, ops); err == nil {
						t.Fatal("difficulty changed after admission")
					}
				}
				req[9] = l.view.Stages[phase].Index
				if _, e := l.handle(now, all, role, town, 2046, req, ops); e == nil {
					t.Fatal("accepted reward before kill")
				}
				if content == 107 && phase == 0 {
					if _, err := l.handle(now, all, role, town, 2356, legionReq(16, 1, 107), ops); err == nil {
						t.Fatal("accepted role before navigation room loaded")
					}
					scene.Loaded = true
					state := send(2356, legionReq(16, 1, 107))
					if l.view.Role != 1 || l.view.Phase != 0 || scene.RaidRoomCleared || len(state) != 2 || state[0].ID != 2864 || state[1].ID != 2356 {
						t.Fatal("role selection prematurely completed navigation room")
					}
					send(2356, legionReq(16, 1, 107))
					if _, e := l.handle(now, all, role, town, 2062, legionReq(48, 100004995, 0), ops); e == nil {
						t.Fatal("crossed before native navigation actor cleared")
					}
					// The roleselect actor (not the player's role selection ACK)
					// reports a genuine C39, which opens the actual exit.
					death := make([]byte, 64)
					binary.LittleEndian.PutUint16(death, 4096)
					binary.LittleEndian.PutUint16(death[4:], uint16(role.ID))
					if _, e := scene.Handle(39, death); e != nil || !scene.RaidRoomCleared {
						t.Fatal("navigation actor death did not open exit", e)
					}
					send(39, nil)
					if l.view.Phase != 1 || l.step != legionReady || !l.readyAt.IsZero() || len(entered) != 1 {
						t.Fatal("navigation room auto-crossed")
					}
					now = now.Add(10 * time.Second)
					send(0, nil)
					if len(entered) != 1 {
						t.Fatal("timer crossed navigation room")
					}
					continue
				}
				loaded, e := scene.Handle(37, make([]byte, 16))
				if e != nil || !scene.Loaded {
					t.Fatal("loading failed", e)
				}
				if content == 106 && phase == 0 {
					if room[4].Body[4] != 0 || room[4].Body[8] != 0 || room[4].Body[9] != 0 || room[5].Body[36] != 0 ||
						len(loaded) != 3 || loaded[0].ID != 37 || loaded[1].ID != 30 || loaded[2].ID != 2194 || len(loaded[2].Body) != 100 {
						t.Fatal("Venus requires post-load event spawns")
					}
				} else if scene.Room.DynamicBoss != 0 || loaded[len(loaded)-1].ID == 2194 {
					t.Fatal("unexpected event monster")
				}
				if content == 107 && len(room) > 0 && room[4].Body[4] != difficulty {
					t.Fatal("wrong Apocalypse entry difficulty")
				}
				if seconds := rule.Timeouts[l.view.Stages[phase].Index]; seconds != 0 {
					out := l.loaded()
					if len(out) != 1 || out[0].ID != 1474 || binary.LittleEndian.Uint32(out[0].Body) != seconds {
						t.Fatal("missing stage clock")
					}
				}
				if phase == 1 {
					// Replay 214's death and C72 from the second Venus master fight.
					failed, key, before := scene, run.key, l.view
					pos := make([]byte, 16)
					pos[0], pos[2], pos[3] = 10, 118, 1
					if _, err := failed.HandleLifeAt(40, 1, pos, now); err != nil || !failed.PlayerDead() {
						t.Fatal("death not recorded", err)
					}
					ret := make([]byte, 16)
					ret[0], ret[1], ret[2] = 1, 2, 1
					restore := failed.RaidExitLife()
					var out []gamewire.RaidPacket
					if content == 106 && difficulty == 2 {
						if !l.armDefeat(failed) || l.readyAt != failed.LegionDefeatAt() || l.armDefeat(failed) {
							t.Fatal("master wipe timer missing or extended")
						}
						now = l.readyAt
						out = send(0, nil)
					} else {
						if content == 106 && (difficulty == 0) != failed.LegionDefeatAt().IsZero() {
							t.Fatal("incorrect Venus coin allowance")
						}
						out = send(72, ret)
					}
					if !slices.ContainsFunc(out, func(p gamewire.RaidPacket) bool {
						return p.Kind == 0 && p.ID == 32 && len(restore) > 0 && slices.Equal(p.Body, restore)
					}) || failed.Active || scene != nil || l.inScene {
						t.Fatal("retreat did not restore life and close the failed encounter")
					}
					if l.step != legionReady || !l.paid || !l.retryPending || l.view.Retries != 1 || l.view.Phase != phase ||
						l.view.Choice != before.Choice || l.view.Submode != before.Submode || l.view.Role != before.Role ||
						l.view.Stages[0].Status != 1 || l.view.Stages[1].Status != 0 || exits != 0 || settled != 0 {
						t.Fatalf("retreat lost paid progress: step=%d phase=%d paid=%t retries=%d", l.step, l.view.Phase, l.paid, l.view.Retries)
					}
					retryDungeon = failed.Dungeon.ID
					now = now.Add(7 * time.Second)
					retry := send(2045, legionReq(16, content, phase))
					if retryDungeon != 0 || scene == nil || scene == failed || scene.Run == "" || scene.Run == failed.Run || run.stage != int(phase) || scene.PlayerDead() || scene.RaidRoomCleared ||
						l.retryPending || l.step != legionFighting || !l.inScene || l.view.Phase != phase || run.key != key || paid != 1 ||
						len(retry) < 7 || retry[2].ID != 27 || len(retry[2].Body) < 3 || !slices.Equal(retry[2].Body[:3], []byte{1, 0, 0}) {
						t.Fatal("retry did not create a fresh encounter within the same attempt")
					}
					if _, e := scene.Handle(37, make([]byte, 16)); e != nil || !scene.Loaded {
						t.Fatal("retry loading failed", e)
					}
				}
				death := make([]byte, 64)
				binary.LittleEndian.PutUint32(death, 4096)
				if content == 106 && phase == 0 {
					// Only the third actor is the hunt target. The two
					// other rank-3 actors can still be alive when it dies.
					binary.LittleEndian.PutUint16(death, 4098)
					death[2] = 1
				}
				binary.LittleEndian.PutUint16(death[4:], uint16(role.ID))
				if _, e := scene.Handle(39, death); e != nil || !scene.RaidRoomCleared {
					t.Fatalf("boss %d not cleared: %v", scene.Room.ID, e)
				}
				now = now.Add(2 * time.Second)
				rewards := send(39, nil)
				if content == 107 && phase == 1 && difficulty > 0 {
					wantBoard := []byte{1, 1, 1, 0}
					if difficulty == 2 {
						wantBoard[3] = 1
					}
					if len(rewards) != 2 || rewards[0].ID != 2864 || rewards[1].ID != 2864 || !slices.Equal(rewards[1].Body[125:129], wantBoard) || rewards[0].Body[9] != 3 || rewards[1].Body[9] != 0 {
						t.Fatal("invalid Apocalypse gate projection")
					}
				}
				send(39, nil)
				send(2046, req)
				if phase == l.last {
					if len(run.result) == 0 || rewards[0].ID != 2252 || binary.LittleEndian.Uint32(rewards[0].Body[2240:]) != run.result[0].Template || rewards[1].ID != 2253 || rewards[1].Body[0] != 1 || l.step != legionMovie {
						t.Fatal("missing expanded result or movie")
					}
					send(2046, req)
					send(1646, []byte{1, 0, 0, 0, 0, 0, 0, 0})
					if l.step != legionResult {
						t.Fatal("result not projected")
					}
				}
				if phase == l.last || content <= 103 {
					ret := make([]byte, 16)
					ret[0], ret[1] = 1, 2
					send(72, ret)
				}
			}
			send(13, nil)
			if paid != 1 || settled != 1 || exits != 1 || len(entered) != test.stages || l.key != 0 || !l.readyAt.IsZero() || town.Position.Area != rule.CampArea {
				t.Fatal(paid, settled, exits, entered, l.step)
			}
			if used, err := store.LegionEntryCount(t.Context(), role.ID, rule.Content, soloWeek(now, rule.Content)); err != nil || used != 1 {
				t.Fatalf("weekly entries after retry = %d, want 1: %v", used, err)
			}
			mail, err := store.PendingCNMail(t.Context(), role.ID, true)
			if err != nil || len(mail) != 0 || role.FatigueUsed != rule.Fatigue {
				t.Fatal("incorrect direct reward or cost", mail, err)
			}
			assertSoloDirectAssets(t, store, role.ID, run.result)
			t.Log("completed", entered, "mail", len(mail))
		})
	}
}

func TestLegionGateAndRetreat(t *testing.T) {
	rule := catalog.LegionSolo{Content: 106, Town: 204, Area: 2, Level: 115, Fame: 41929, EntryLimit: 3, SelectionSeconds: 60, Maps: []catalog.Dungeon{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}}
	all := map[uint16]catalog.LegionSolo{106: rule}
	role := characters.Role{ID: 2, Level: 115, Fame: 120760}
	town := &world.Session{Role: role, Transient: true, Position: characters.Position{Town: 204}}
	var l legionSession
	now := time.Now()
	used := uint16(3)
	var charges, exits int
	ops := legionOps{
		used: func(catalog.LegionSolo) (uint16, error) { return used, nil },
		enter: func(_ catalog.LegionSolo, d catalog.Dungeon, first bool) ([]gamewire.RaidPacket, error) {
			if !first || d.ID != 1 {
				return nil, fmt.Errorf("unexpected enter")
			}
			charges++
			return nil, nil
		},
		exit: func() []gamewire.RaidPacket { exits++; return nil },
	}
	send := func(id uint16, p []byte, wantErr bool) {
		t.Helper()
		out, e := l.handle(now, all, role, town, id, p, ops)
		if (e != nil) != wantErr || e != nil && out != nil {
			t.Fatalf("C%d: %v %v", id, e, out)
		}
	}
	send(12, legionPartyRequest(34), false)
	send(2043, legionReq(8, 106, 0), true)
	used = 0
	send(2043, legionReq(8, 105, 0), true)
	send(2043, legionReq(8, 106, 0), false)
	now = l.readyAt
	send(0, nil, false)
	send(2045, legionReq(16, 106, 0), true)
	send(2291, legionReq(16, 1, -1), false)
	send(2291, legionReq(16, 2, 1), true)
	now = l.readyAt
	send(0, nil, false)
	send(2045, legionReq(16, 106, 1), true)
	send(2045, legionReq(16, 106, 0), false)
	send(42, nil, false)
	if charges != 1 || exits != 1 || l.step != legionLobby || l.inScene || !l.readyAt.IsZero() {
		t.Fatal(charges, exits, l)
	}
}
