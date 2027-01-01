package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/channel"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
	"dnflocal/internal/world"
)

func soloStore(t *testing.T) (*characters.Store, characters.Role) {
	t.Helper()
	ctx := t.Context()
	store, err := characters.Open(filepath.Join(t.TempDir(), "solo.db"), characters.Policy{InitialFatigue: 156})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	for _, open := range []func(context.Context) error{store.OpenGameplay, store.OpenQuestsAndWallets, store.OpenMail, store.OpenAdmin} {
		if err = open(ctx); err != nil {
			t.Fatal(err)
		}
	}
	role, err := store.Create(ctx, "Solo", 11, make([]byte, 12))
	if err != nil {
		t.Fatal(err)
	}
	role.Level, role.Fame, role.Awakening, role.Growth = 115, 120760, 3, 1
	return store, role
}

func TestSoloEntryAndWeek(t *testing.T) {
	store, role := soloStore(t)
	town := &world.Session{Store: store, Role: role, Transient: true}
	now := time.Date(2026, 12, 25, 22, 0, 0, 0, time.UTC)
	if soloWeek(now, 14) != "2026-12-26" || soloWeek(now.Add(-time.Second), 14) != "2026-12-19" || soloWeek(now, 104) != "2026-12-24" {
		t.Fatal("wrong CN reward reset")
	}
	m := raidSession{rule: catalog.RaidRecruitment{Raid: 14, Normal: []catalog.RaidTicket{{Item: 10362432, Count: 3}}}}
	if _, err := m.checkEntry(town, 8); err == nil {
		t.Fatal("missing ticket accepted")
	}
	var run soloRun
	if _, err := run.pay(now, town, &role, 101, 8, nil, 3); err != nil || role.FatigueUsed != 8 {
		t.Fatal(err, role.FatigueUsed)
	}
	if _, err := run.pay(now, town, &role, 101, 8, nil, 3); err == nil || role.FatigueUsed != 8 {
		t.Fatal("duplicated entry")
	}
}

func TestSoloRaidFromCreateToMailbox(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		t.Skip("set DNF_TEST_SCRIPT_CACHE")
	}
	a, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	stages, err := catalog.ImportMichaelaStages(a)
	if err != nil {
		t.Fatal(err)
	}
	home, err := catalog.ImportMichaelaHome(a)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := loadSoloCatalog(a, stages)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.modeCount() != 29 {
		t.Fatalf("expected 29 raid modes, got %d", snapshot.modeCount())
	}
	wc, err := catalog.LoadWorld(filepath.Join(filepath.Dir(path), "world.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range localRaidRoutes {
		id := route.raid
		if id == 0 {
			continue
		}
		modes := map[byte][]string{
			2: {"normal", "single"}, 3: {"normal", "single"},
			6: {"normal", "hard", "single", "apc"}, 7: {"normal", "single", "apc"},
			8: {"normal", "hard"}, 11: {"normal", "hard"},
			12: {"normal", "hard", "single", "match"}, 13: {"normal"},
			14: {"normal", "hard", "heroes", "single", "match"},
			15: {"normal", "hard", "single", "match"},
		}[id]
		for _, mode := range modes {
			t.Run(fmt.Sprintf("channel_%d_%s", route.typ, mode), func(t *testing.T) {
				store, role := soloStore(t)
				now := time.Date(2026, 12, 29, 10, 16, 0, 0, time.Local)
				town := &world.Session{Transient: true, Store: store, Role: role, Position: characters.Position{Town: route.town, Area: 1}}
				rule, err := route.recruitment(a)
				if err != nil {
					t.Fatal(err)
				}
				m := raidSession{rule: rule, course: snapshot.raids[id], routes: snapshot.modes[id]}
				c := channel.Config{Type: route.typ, ServerID: 2, ChannelID: 73}
				if id == 13 {
					c.ChannelID = 71
				}
				body, _ := hex.DecodeString("0e03000000323134000000070000000000000000000000000000000000000000")
				body[0] = id
				switch mode {
				case "single":
					body[8] = 1
					if id >= 12 {
						body[12] = 2
					}
				case "hard":
					body[9] = 1
					if id >= 11 {
						body[12] = 1
					}
				case "match":
					body[12] = 3
				case "heroes":
					body[12] = 4
					if id == 14 && route.typ == 112 {
						events := m.pickerEvents565(route.typ, []uint16{899})
						if len(events) != 2 || events[1] != 2816 {
							t.Fatalf("missing Nightmare tab %v", events)
						}
					}
				case "apc":
					body[8], body[10] = 1, 3
				}
				if _, err = m.handle(now, c, home, role, town, 656, body); err != nil {
					t.Fatal(err)
				}
				if m.roster.Request.Difficulty() != mode || len(m.course) == 0 || &m.course[0] != &snapshot.modes[id][mode][0] {
					t.Fatalf("wrong course for %d/%s", id, mode)
				}
				if id == 14 && mode == "heroes" && (len(m.course) != 5 || m.course[0].ID != 100004601 || m.course[4].ID != 400002235 || m.course[0].MinimumFame != 60153) {
					t.Fatal("unexpected Diregie Nightmare route or entry requirement")
				}
				first, tickets := m.course[0], m.tickets()
				// A duplicate C656 may refresh the lobby, a different difficulty
				// must never replace a paid or pending run on the same connection.
				if _, err = m.handle(now, c, home, role, town, 656, body); err != nil {
					t.Fatal(err)
				}
				if mode != "normal" {
					other := append([]byte(nil), body...)
					other[8], other[9], other[10], other[12] = 0, 0, 0, 0
					if _, err = m.handle(now, c, home, role, town, 656, other); err == nil || &m.course[0] != &snapshot.modes[id][mode][0] {
						t.Fatal("replaced active course")
					}
				}
				if id == 14 {
					town.Catalog = &wc
					raw, _ := hex.DecodeString("e400000002000000d7029c0005e400000001004fecf505000000000000000000")
					req, err := gamewire.DecodeAreaChange(raw)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := town.Handle(36, raw); err == nil || town.Position.Area != 1 {
						t.Fatal("expected the original off-deck marker to be rejected")
					}
					wrong := req
					wrong.Extra++
					for _, unchanged := range [][]byte{
						m.lobbyLanding(c, role.ID+1, town, req, raw),
						m.lobbyLanding(c, role.ID, town, wrong, raw),
						(&raidSession{}).lobbyLanding(c, role.ID, town, req, raw),
					} {
						if binary.LittleEndian.Uint16(unchanged[10:]) != 156 {
							t.Fatal("changed a transfer outside the raid lobby")
						}
					}
					move := m.lobbyLanding(c, role.ID, town, req, raw)
					packets, err := handleEventTown(false, nil, town, 36, move)
					if err != nil || len(packets) != 3 || packets[0].ID != 36 || packets[0].Body[0] != 1 ||
						town.Position.Area != 2 || town.Position.X != 727 || town.Position.Y != 204 ||
						binary.LittleEndian.Uint16(raw[10:]) != 156 {
						t.Fatalf("Diregie airship transfer: %+v, %v", town.Position, err)
					}
				} else {
					town.Position.Area = 2
				}
				if id == 2 && mode == "single" {
					town.Position.Area = 33
				}
				if _, err = m.syncLobby(c, role.ID, town); err != nil || uint32(m.roster.Area) != town.Position.Area {
					t.Fatalf("lobby sync: %d / %d, %v", m.roster.Area, town.Position.Area, err)
				}
				cmd := uint16(2089)
				start, _ := hex.DecodeString("80000100000001000000000000000000")
				if id == 13 {
					start[0] = 0x1a
				}
				if id == 2 {
					cmd, start = 658, nil
				}
				if first.MinimumFame > 0 {
					low := role
					low.Fame = first.MinimumFame - 1
					if _, err = m.handle(now, c, home, low, town, cmd, start); err == nil || m.roster.State != 0 || !m.readyAt.IsZero() {
						t.Fatal("admitted below minimum fame")
					}
				}
				if _, err = m.handle(now, c, home, role, town, cmd, start); err != nil || m.roster.State != 1 {
					t.Fatalf("start: %v", err)
				}
				if id == 14 {
					for i := 1; i <= 2; i++ {
						if _, err = m.handle(now.Add(time.Duration(i)*time.Second), c, home, role, town, 166, nil); err != nil || m.readyAt != now.Add(25*time.Second) {
							t.Fatal("countdown", err)
						}
					}
				}
				if id == 3 && mode == "single" && m.readyAt.Sub(now) != 25*time.Second {
					t.Fatal("wrong guide countdown")
				}
				var run soloRun
				if _, _, err = m.enterSolo(now, home, town, &role, &run); err == nil {
					t.Fatal("early entry")
				}
				now = m.readyAt
				scene, packets, err := m.enterSolo(now, home, town, &role, &run)
				if err != nil || scene == nil && id != 14 || len(packets) == 0 || m.roster.State != 2 {
					t.Fatal("world", err)
				}
				if id == 14 {
					assertDiregieWaiting(t, &m, &run, scene, packets)
					if _, _, err = m.enterSolo(now.Add(time.Minute), home, town, &role, &run); err == nil {
						t.Fatal("duplicate countdown triggered admission")
					}
				}
				if id == 15 {
					if _, err = scene.Handle(37, make([]byte, 16)); err != nil {
						t.Fatal(err)
					}
					rooms, location := m.michaelaStages(), byte(7)
					if mode == "hard" {
						location = 3
					}
					if mode == "match" {
						location = 101
					}
					if mode == "single" {

						for _, loc := range []byte{104, 114, 124, 134} {
							if _, ok := gamewire.MichaelaTarget(uint32(loc), true, now); ok {
								location = loc
							}
						}
					}
					scene, _, err = m.travel(now, scene, town, home, rooms, 2367, []byte{0, location, 0, 0, 0, 0, 0, 0})
					if err != nil {
						t.Fatal(err)
					}
					run.chooseMichaela(scene.Dungeon, m.course)
				}
				pool := snapshot.raidPool(m.roster)
				for _, card := range pool {
					for _, maxRoll := range []bool{false, true} {
						rewards, e := catalog.RollRaidRewards([]catalog.RaidReward{card}, func(n uint64) uint64 {
							if maxRoll {
								return n - 1
							}
							return 0
						})
						if e != nil {
							t.Fatal(e)
						}
						if _, e = soloMail(rewards); e != nil {
							t.Fatal(e)
						}
					}
				}
				total := len(run.stages)
				if len(pool) == 0 || &pool[0] != &snapshot.pools[id][mode][0] {
					t.Fatal("wrong reward table")
				}
				weekly := id == 15 && mode == "single"
				want := len(m.course)
				if weekly {
					want = 1
				} else if id == 14 && (mode == "heroes" || mode == "hard") {
					want = 3
				}
				if total != want {
					t.Fatal("incorrect course length", total)
				}
				for index := 0; index < total; index++ {
					if id == 14 {
						assertDiregieWaiting(t, &m, &run, scene, packets)
						scene = selectDiregieForTest(t, now.Add(time.Second), &m, &run, town, 2367, 0)
					}
					if run.stage != index || scene == nil {
						t.Fatal("missing stage", index)
					}
					if id < 13 {
						rows := gamewire.SoloEnteredPackets(m.roster, scene.Dungeon.ID)
						if len(rows) == 0 {
							t.Fatal("missing board update", scene.Dungeon.ID)
						}
						for _, p := range rows {
							if p.ID != 572 {
								continue
							}
							active := false
							for j := 2; j < len(p.Body)-4; j += 5 {
								if binary.LittleEndian.Uint32(p.Body[j:]) == scene.Dungeon.ID && p.Body[j+4] == 0 {
									active = true
								}
							}
							if !active {
								t.Fatal("active room missing on board", scene.Dungeon.ID)
							}
						}
					}
					if _, err = scene.Handle(37, make([]byte, 16)); err != nil {
						t.Fatal(err)
					}
					if _, _, e := run.advance(now, &m, town, scene, pool, true); e == nil {
						t.Fatal("cleared without boss")
					}
					for _, monster := range scene.Room.Monsters {
						if monster.Rank != 3 {
							continue
						}
						p := make([]byte, 64)
						binary.LittleEndian.PutUint32(p, 4096+monster.Row)
						binary.LittleEndian.PutUint16(p[4:], uint16(role.ID))
						if _, err = scene.Handle(39, p); err != nil {
							t.Fatal(err)
						}
					}
					now = now.Add(5 * time.Second)
					scene, packets, err = run.advance(now, &m, town, scene, pool, true)
					if err != nil || len(packets) == 0 {
						t.Fatal("advance", index, err)
					}
				}
				if scene != nil || m.roster.Key != 0 || run.key != "" {
					t.Fatal("stale battle")
				}
				body[8], body[9], body[10], body[12] = 0, 0, 0, 0
				if _, err = m.handle(now, c, home, role, town, 656, body); err != nil || &m.course[0] != &snapshot.modes[id]["normal"][0] {
					t.Fatal("failed to recruit again", err)
				}
				ctx := t.Context()
				count, err := store.SoloRewardCount(ctx, role.ID, uint16(id), soloWeek(now, uint16(id)))
				if err != nil || count != 1 {
					t.Fatal("receipt", count, err)
				}
				mail, err := store.PendingCNMail(ctx, role.ID, true)
				if err != nil || len(mail) != 0 {
					t.Fatal("unexpected mail in empty inventory", mail, err)
				}
				rows, e := store.Items(ctx, role.ID)
				if e != nil || len(rows) == 0 {
					t.Fatal("no direct assets", rows, e)
				}
				t.Logf("raid %d: %d battles, %d mails, fame %d, tickets %v, fatigue %d", id, total, len(mail), first.MinimumFame, tickets, first.EntryFatigue)
			})
		}
	}
	if len(snapshot.weekly) != 4 {
		t.Fatal("missing weekly encounters")
	}
	for id, d := range snapshot.weekly {
		if id < 100005226 || id > 100005229 || d.Start != [2]byte{1, 2} {
			t.Fatal("weekly stage mismatch", id)
		}
		checkSoloCombatMap(t, d)
	}
	for id, l := range snapshot.legions {
		store, role := soloStore(t)
		town := &world.Session{Store: store, Role: role}
		var run soloRun
		now := time.Now()
		if _, err = run.pay(now, town, &role, id, l.Fatigue, nil, l.EntryLimit); err != nil {
			t.Fatal(err)
		}
		pool := snapshot.legionRewards[id]
		if paid, err := run.settle(now, town, id, l.Limit, pool, true); !paid || err != nil {
			t.Fatal(id, err)
		}
		mails, err := store.PendingCNMail(t.Context(), role.ID, true)
		if err != nil || len(mails) != 0 {
			t.Fatal(id, mails, err)
		}
		assertSoloDirectAssets(t, store, role.ID, run.result)
		t.Logf("legion %d: item %d x%d, fatigue %d, limit %d", id, l.Reward, l.Quantity, l.Fatigue, l.Limit)
	}
}

func assertSoloDirectAssets(t *testing.T, store *characters.Store, role int64, awards []characters.MailAttachment) {
	t.Helper()
	items, e := store.Items(t.Context(), role)
	if e != nil {
		t.Fatal(e)
	}
	got := map[uint32]uint32{}
	for _, it := range items {
		if it.ID > 0 {
			got[it.Template]++
		} else {
			got[it.Template] += it.Quantity
		}
	}
	want := map[uint32]uint32{}
	for _, a := range awards {
		want[a.Template] += a.Count
	}
	for id, n := range want {
		if got[id] < n {
			t.Fatalf("missing actual reward %d got=%d want=%d", id, got[id], n)
		}
	}
}
