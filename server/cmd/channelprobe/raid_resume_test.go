package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/channel"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
	"dnflocal/internal/tutorial"
	"dnflocal/internal/world"
)

func TestRaidResumePaidRetreat(t *testing.T) {
	store, role := soloStore(t)
	ctx := t.Context()
	if _, err := store.GrantBagItem(ctx, role.ID, "ticket", 10362432, 3, 999, "[etc]"); err != nil {
		t.Fatal(err)
	}
	c := channel.Config{Type: 45, ServerID: 2, ChannelID: 73}
	town := &world.Session{Store: store, Role: role, Transient: true, Position: characters.Position{Town: 57, Area: 2, X: 555, Y: 333}}
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.Local)
	actor := uint16(role.ID)
	key := gamewire.RaidKey(actor, 2, 73)
	m := raidSession{
		rule:   catalog.RaidRecruitment{Raid: 2, Parties: 4, Normal: []catalog.RaidTicket{{Item: 10362432, Count: 3}}},
		roster: gamewire.RaidRoster{Actor: actor, Key: key, Name: role.Name, Level: role.Level, Area: 2, Request: gamewire.RaidCreateRequest{Raid: 2, Title: []byte("Solo")}},
	}
	for i := range uint32(2) {
		m.course = append(m.course, catalog.Dungeon{ID: 291100340 + i, NoExperience: true, NoFatigue: true, EntryFatigue: 8, MinimumFame: 8900,
			Rooms: []catalog.Room{{ID: 1000 + i, Monsters: []catalog.Monster{{Template: 90 + i, Level: 100, Rank: 3}}}}})
	}
	var run soloRun
	home := catalog.Dungeon{}
	if _, _, err := m.handleSolo(now, c, home, role, town, 658, nil, &run); err != nil {
		t.Fatal(err)
	}
	now = m.readyAt
	scene, _, err := m.enterSolo(now, home, town, &role, &run)
	if err != nil || role.FatigueUsed != 8 {
		t.Fatal(err, role.FatigueUsed)
	}
	if _, err := m.checkEntry(town, 8); err == nil {
		t.Fatal("expected ticket to be consumed")
	}
	admission := run.key
	if _, err := scene.Handle(37, make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	kill := make([]byte, 64)
	binary.LittleEndian.PutUint32(kill, 4096)
	binary.LittleEndian.PutUint16(kill[4:], actor)
	if _, err := scene.Handle(39, kill); err != nil {
		t.Fatal(err)
	}
	if _, err := m.retreatSolo(scene, town, &run, 42, nil); err == nil || !scene.Active {
		t.Fatal("retreated after clear")
	}
	scene, _, err = run.advance(now, &m, town, scene, nil, false)
	if err != nil || run.stage != 1 {
		t.Fatal("advance", err)
	}
	for _, id := range []uint16{72, 0, 42} {
		if _, err := scene.Handle(37, make([]byte, 16)); err != nil {
			t.Fatal(err)
		}
		if _, err := m.retreatSolo(scene, town, &run, 72, []byte{1, 2}); err == nil {
			t.Fatal("truncated retreat accepted")
		}
		var request []byte
		if id == 72 {
			request = make([]byte, 16)
			request[0], request[1], request[2] = 1, 2, 1
		}
		if id != 42 {
			death := make([]byte, 16)
			binary.LittleEndian.PutUint16(death, 720)
			binary.LittleEndian.PutUint16(death[2:], 275)
			if _, err := scene.HandleLifeAt(40, 1, death, now); err != nil {
				t.Fatal(err)
			}
			if !m.armSoloRetreat(scene, &run, now) || m.armSoloRetreat(scene, &run, now.Add(time.Second)) || !run.nextAt.Equal(now.Add(tutorial.SoloDeathTimeout)) {
				t.Fatal("death timeout")
			}
			if id == 0 {
				now = run.nextAt
				run.nextAt = time.Time{}
				if !m.soloDefeated(scene, &run) {
					t.Fatal("timeout")
				}
			}
		}
		out, err := m.retreatSolo(scene, town, &run, id, request)
		if err != nil || scene.Active || scene.PlayerDead() || !m.atCamp || m.roster.Key != key || run.stage != 1 || !run.nextAt.IsZero() || run.key != admission || !run.started.Equal(m.started) {
			t.Fatal("invalid withdrawal", err)
		}
		healed, ack := false, false
		for _, p := range out {
			if p.ID == 9 || p.ID == 578 && bytes.Equal(p.Body, gamewire.RaidRemove(key)) {
				t.Fatal("disbanded")
			}
			if p.ID == 32 {
				healed = bytes.Equal(p.Body, gamewire.CharacterLifeState(actor, true, 720, 275))
			}
			if p.Kind == 1 && p.ID == id {
				ack = true
			}
		}
		if healed != (id != 42) || ack != (id != 0) {
			t.Fatal("wrong death or command response", id)
		}
		if _, out, err := m.handleSolo(now, c, home, role, town, 650, make([]byte, 8), &run); err != nil || len(out) != 1 || !bytes.Equal(out[0].Body, gamewire.RaidEntryCost(actor)) {
			t.Fatal("queried second ticket", err)
		}
		low := role
		low.Fame = 0
		if _, _, err := m.handleSolo(now, c, home, low, town, 658, nil, &run); err == nil || !m.atCamp {
			t.Fatal("resumed without fame")
		}
		wrong := c
		wrong.ChannelID++
		if _, _, err := m.handleSolo(now, wrong, home, role, town, 658, nil, &run); err == nil || !m.atCamp {
			t.Fatal("resumed on wrong channel")
		}
		prior := scene
		scene, out, err = m.handleSolo(now, c, home, role, town, 658, nil, &run)
		if err != nil || scene == nil || scene.Run == prior.Run || !scene.Active || scene.PlayerDead() || scene.Dungeon.ID != 291100341 || scene.Room.ID != 1001 || m.atCamp || m.roster.State != 2 || run.stage != 1 || run.key != admission || len(out) == 0 {
			t.Fatal("failed to resume", err)
		}
		if again, out, err := m.handleSolo(now, c, home, role, town, 658, nil, &run); err != nil || again != nil || len(out) != 1 || out[0].ID != 658 {
			t.Fatal("duplicate start", err)
		}
	}
	if used, _, err := store.FatigueState(ctx, role.ID); err != nil || used != 8 {
		t.Fatal("duplicate cost", used, err)
	}
	if n, err := store.SoloRewardCount(ctx, role.ID, run.content, soloWeek(now, run.content)); err != nil || n != 0 {
		t.Fatal("premature settlement", n, err)
	}
	if _, err := scene.Handle(37, make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.retreatSolo(scene, town, &run, 42, nil); err != nil {
		t.Fatal(err)
	}
	leave := make([]byte, 8)
	binary.LittleEndian.PutUint16(leave, actor)
	if _, _, err := m.handleSolo(now, c, home, role, town, 657, leave, &run); err != nil || m.atCamp || m.roster.Key != 0 {
		t.Fatal("failed to abandon", err)
	}
	if _, _, err := m.handleSolo(now, c, home, role, town, 658, nil, &run); err == nil {
		t.Fatal("resumed after leaving party")
	}
}

func TestRaidResumeCN(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		t.Skip("requires CN script cache")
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
	x, err := loadSoloCatalog(a, stages)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.Local)
	n, settled := 0, 0
	for id, modes := range x.modes {
		var channelType, townID uint32
		for _, route := range localRaidRoutes {
			if route.raid == id {
				channelType, townID = route.typ, route.town
				break
			}
		}
		c := channel.Config{Type: channelType, ServerID: 2, ChannelID: 73}
		cmd, start := uint16(2089), make([]byte, 16)
		start[2] = 1
		if id == 2 {
			cmd, start = 658, nil
		}
		for mode, course := range modes {
			if id == 15 && mode == "single" {
				continue
			}
			store, role := soloStore(t)
			town := &world.Session{Role: role, Store: store, Transient: true, Position: characters.Position{Town: townID, Area: 2}}
			options := [6]byte{}
			switch mode {
			case "single":
				options[0] = 1
				if id >= 12 {
					options[4] = 2
				}
			case "apc":
				options[0], options[2] = 1, 3
			case "match":
				options[4] = 3
			case "hard":
				options[1] = 1
				if id >= 11 {
					options[4] = 1
				}
			case "heroes":
				options[4] = 4
			}
			req := gamewire.RaidCreateRequest{Raid: id, Title: []byte("Solo"), Options: options}
			actor := uint16(role.ID)
			m := raidSession{started: now, rule: catalog.RaidRecruitment{Raid: id, Parties: 3}, course: course,
				roster: gamewire.RaidRoster{Key: gamewire.RaidKey(actor, 2, 73), Actor: actor, Name: role.Name, Level: role.Level, Party: 1, State: 2, Area: 2, Request: req}}
			var s soloRun
			if _, err := s.pay(now, town, &role, uint16(id), course[0].EntryFatigue, nil, 0); err != nil {
				t.Fatal(err)
			}
			s.stages = course
			if req.Difficulty() != mode {
				t.Fatal(id, mode)
			}
			if id == 15 && m.paidSolo(&s) {
				t.Fatal("Michaela board intercepted")
			}
			current, _, err := m.scene(course[0], town.Position)
			if err != nil {
				t.Fatal(id, mode, err)
			}
			if id == 14 {
				s.stages, err = m.diregiePlan()
				if err != nil {
					t.Fatal(mode, err)
				}
				m.atCamp, current = true, nil
			}
			pool := x.raidPool(m.roster)
			for i, d := range s.stages {
				if id == 14 {
					if current != nil {
						t.Fatal("advanced automatically")
					}
					current = selectDiregieForTest(t, now, &m, &s, town, 2367, 0)
				}
				if current == nil || current.Dungeon.ID != d.ID || s.stage != i {
					t.Fatal("wrong room", id, mode, i)
				}
				if _, err := current.Handle(37, make([]byte, 16)); err != nil {
					t.Fatal(err)
				}
				if id != 15 || i > 0 {
					if _, err := m.retreatSolo(current, town, &s, 42, nil); err != nil {
						t.Fatal(id, mode, i, err)
					}
					next, _, err := m.handleSolo(now, c, home, role, town, cmd, start, &s)
					if id == 14 {
						if err != nil || next != nil || !m.atCamp || m.roster.State != 2 {
							t.Fatal("repeated start forced a raid entry", mode, err)
						}
						next = selectDiregieForTest(t, now, &m, &s, town, 2366, 0)
					}
					if err != nil || next == nil || next.Dungeon.ID != d.ID || next.Room.ID != current.Room.ID || s.stage != i || m.roster.Request.Difficulty() != mode {
						t.Fatal(id, mode, i, err)
					}
					current = next
					if _, err := current.Handle(37, make([]byte, 16)); err != nil {
						t.Fatal(err)
					}
					n++
				}
				for _, monster := range current.Room.Monsters {
					if monster.Rank != 3 {
						continue
					}
					kill := make([]byte, 64)
					binary.LittleEndian.PutUint32(kill, 4096+monster.Row)
					binary.LittleEndian.PutUint16(kill[4:], actor)
					if _, err := current.Handle(39, kill); err != nil {
						t.Fatal(id, mode, i, err)
					}
				}
				prior := current
				current, _, err = s.advance(now, &m, town, current, pool, false)
				if err != nil {
					t.Fatal(id, mode, i, err)
				}
				if _, _, err = s.advance(now, &m, town, prior, pool, false); err == nil {
					t.Fatal("replayed advance", id, mode, i)
				}
			}
			if current != nil || m.roster.Key != 0 || s.key != "" {
				t.Fatal("leftover raid", id, mode)
			}
			count, err := store.SoloRewardCount(t.Context(), role.ID, uint16(id), soloWeek(now, uint16(id)))
			if err != nil || count != 1 {
				t.Fatal("settlement", id, mode, count, err)
			}
			mail, err := store.PendingCNMail(t.Context(), role.ID, true)
			if err != nil || len(mail) == 0 {
				t.Fatal("missing mail", id, mode, err)
			}
			settled++
		}
	}
	if n == 0 || settled != 28 {
		t.Fatal("rooms", n, "settlements", settled)
	}
	t.Log("sequential raid encounters", n, "settled modes", settled)
}
