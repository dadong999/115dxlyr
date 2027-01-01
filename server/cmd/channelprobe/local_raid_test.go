package main

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/channel"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
	"dnflocal/internal/world"
)

func localRaidSeed(t *testing.T) channel.Config {
	t.Helper()
	c, err := channel.Load("../../configs/channel.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err = c.WithScriptFixture("../../../launcher/fixtures/script-v5-17gid-cn.bin")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	data := make([]byte, 80)
	for i, v := range []uint32{1, 2, 1} {
		binary.LittleEndian.PutUint32(data[i*4:], v)
	}
	copy(data[12:], "#ch.33")
	binary.LittleEndian.PutUint32(data[32:], 10)
	if err = os.WriteFile(filepath.Join(dir, "directory.bin"), data, 0600); err != nil {
		t.Fatal(err)
	}
	c, err = c.WithDirectoryFixtures(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLocalRaidCatalog(t *testing.T) {
	dir := os.Getenv("DNF_TEST_CATALOG_DIR")
	if dir == "" {
		t.Skip("set DNF_TEST_CATALOG_DIR to the merged CN catalogs")
	}
	base := localRaidSeed(t)
	wc, err := catalog.LoadWorld(filepath.Join(dir, "world.json"))
	if err != nil {
		t.Fatal(err)
	}
	qc, err := catalog.LoadQuests(filepath.Join(dir, "quests.json"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := pvf.OpenScriptCache(filepath.Join(dir, "scripts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	table, err := world.LoadChannelTownTable(a, &wc)
	if err != nil {
		t.Fatal(err)
	}
	c, raids, err := withLocalRaids(base, table, &wc, &qc)
	if err != nil {
		t.Fatal(err)
	}
	if want := []uint32{82, 45, 50, 67, 68, 76, 78, 93, 98, 111, 112, 121, 81, 84, 91, 96, 99, 119, 107, 120, 126}; !slices.Equal(raids.types, want) {
		t.Errorf("available raid channels %v, expected %v", raids.types, want)
		for _, route := range localRaidRoutes {
			if !raids.enabled(route.typ) {
				t.Logf("excluded %+v row=%d room=%+v rule=%+v", route, base.LocalChannelRows()[route.typ], table.Rooms[route.typ], table.Admissions[route.typ])
			}
		}
	}
	_, ids, err := c.WithDirectoryPortBase(40629)
	if err != nil {
		t.Fatal(err)
	}
	// 特殊频道(交易行/五陵/云上长安/梦境之塔/赤红铁矿/竞拍厅/世界领主/
	// 悖论迷宫/余烬之抵抗)排在攻坚/军团记录之后,各自拥有独立端口。
	special := []uint32{3, 56, 69, 100, 106, 110, 113, 118, 130}
	if len(ids) != 1+len(raids.types)+len(special) || ids[0].Type != 22 || ids[0].Port != 40629 || ids[1].Type != 82 || ids[1].ChannelNo != 20 || ids[1].Port != 40630 {
		t.Errorf("incorrect local directory length=%d raids=%d ids=%+v", len(ids), len(raids.types), ids)
	}
	seenTypes := map[uint32]bool{}
	for _, id := range ids {
		seenTypes[id.Type] = true
	}
	for _, typ := range special {
		if !seenTypes[typ] {
			t.Errorf("special channel type %d missing from local directory", typ)
		}
	}
	for _, typ := range special {
		if room, ok := table.Rooms[typ]; ok {
			if _, ok := table.Admissions[typ]; !ok {
				t.Errorf("special channel %d has room %+v but no admission", typ, room)
			}
		}
	}
	t.Logf("directory %+v", ids)
	for _, route := range localRaidRoutes {
		if route.raid == 0 {
			continue
		}
		rule, err := route.recruitment(a)
		if err != nil || rule.Raid != route.raid || rule.Parties == 0 || rule.HardParties == 0 {
			t.Errorf("missing channel %d raid rules: %+v %v", route.typ, rule, err)
		}
	}
	checkLocalRaidAdmission(t, raids)
	delete(qc.Quests, 21019)
	if _, reduced, err := withLocalRaids(base, table, &wc, &qc); err != nil || reduced.enabled(82) || !reduced.enabled(45) {
		t.Fatalf("route survived missing unlock quest or removed an unrelated route: %v %v", reduced.types, err)
	}
	qc.Source.Checksum = ""
	if _, _, err := withLocalRaids(base, table, &wc, &qc); err == nil {
		t.Fatal("mismatched catalogs accepted")
	}
}

func checkLocalRaidAdmission(t *testing.T, raids localRaidChannels) {
	t.Helper()
	ctx := context.Background()
	s, err := characters.Open(filepath.Join(t.TempDir(), "raid.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, open := range []func(context.Context) error{s.OpenGameplay, s.OpenQuests, s.OpenWorld} {
		if err := open(ctx); err != nil {
			t.Fatal(err)
		}
	}
	role, err := s.Create(ctx, "RaidTest", 11, make([]byte, 12))
	if err != nil {
		t.Fatal(err)
	}
	src := raids.wc.Source.Checksum
	normal := characters.Position{Town: 38, Area: 1, X: 550, Y: 234}
	if err := s.SavePosition(ctx, role.ID, src, normal); err != nil {
		t.Fatal(err)
	}
	reject := func(r characters.Role, completed bool, typ uint32, want string) {
		t.Helper()
		if p, err := raids.landing(ctx, s, r, completed, typ); err == nil || !strings.Contains(err.Error(), want) || p != (characters.Position{}) {
			t.Fatalf("type %d expected rejection %q, got %+v %v", typ, want, p, err)
		}
	}
	reject(role, true, 82, "tutorial_incomplete")
	if err := s.MarkTutorialComplete(ctx, role.ID, src); err != nil {
		t.Fatal(err)
	}
	reject(role, true, 82, "level_below_channel_requirement")
	stale := role
	stale.Level = 115
	reject(stale, true, 82, "state has changed")
	if _, _, err := s.AddExperience(ctx, role.ID, "raid-xp", 500, func(uint64) byte { return 110 }); err != nil {
		t.Fatal(err)
	}
	role.Level = 110
	reject(role, false, 82, "tutorial_incomplete")
	reject(role, true, 82, "unlock_quest_incomplete")
	if err := s.AcceptQuest(ctx, role.ID, 21019, src, 0); err != nil {
		t.Fatal(err)
	}
	reject(role, true, 82, "unlock_quest_incomplete")
	finish := func(id uint16) {
		t.Helper()
		if _, err := s.FinishQuest(ctx, role.ID, id, src, catalog.QuestReward{}, func(uint64) byte { return role.Level }); err != nil {
			t.Fatal(err)
		}
	}
	finish(21019)
	if p, err := raids.landing(ctx, s, role, true, 82); err != nil || p != (characters.Position{Town: 152, Area: 0, X: 562, Y: 234}) {
		t.Fatalf("Bakal entry %+v %v", p, err)
	}
	if _, _, err := s.AddExperience(ctx, role.ID, "raid-max", 500, func(uint64) byte { return 115 }); err != nil {
		t.Fatal(err)
	}
	role.Level = 115
	for _, quest := range []uint16{8672, 6224, 12312, 12422, 13763, 21092, 21284, 22735} {
		if err := s.AcceptQuest(ctx, role.ID, quest, src, 0); err != nil {
			t.Fatal(err)
		}
		finish(quest)
	}
	for _, typ := range raids.types {
		p, err := raids.landing(ctx, s, role, true, typ)
		if err != nil || p.Town != raids.table.Rooms[typ].Town || !raids.allowTown(typ, p.Town) || raids.allowTown(typ, normal.Town) || raids.allowTown(22, p.Town) {
			t.Errorf("type %d unexpected raid landing %+v %v", typ, p, err)
		}
		if route, ok := raidRoute(typ); ok && route.raid != 0 {
			m := raidSession{rule: catalog.RaidRecruitment{Raid: route.raid}}
			p.Area = 2
			town := world.Session{Transient: true, Catalog: raids.wc, Store: s, Role: role, Position: p}
			if !m.returnToRecruitment(&town) || town.Position.Area != 1 || m.returnToRecruitment(&town) {
				t.Errorf("type %d bad disband placement %+v", typ, town.Position)
			}
			if route.raid == 2 {
				town.Position.Area = 33
				if !m.returnToRecruitment(&town) {
					t.Fatal("failed to leave guide room")
				}
			}
		}
	}
	saved, err := s.LoadPosition(ctx, role.ID, src, characters.Position{})
	if err != nil || saved != normal || !raids.allowTown(22, saved.Town) || raids.enabled(22) || raids.allowTown(93, 152) {
		t.Fatalf("ordinary return position %+v %v", saved, err)
	}
}
