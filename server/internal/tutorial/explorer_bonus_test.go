package tutorial

import (
	"encoding/binary"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

func explorerClearFixture(t *testing.T) *Session {
	t.Helper()
	ctx := t.Context()
	store, err := characters.Open(filepath.Join(t.TempDir(), "bonus.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err = store.OpenGameplay(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := store.Create(ctx, "BonusTest", 16, make([]byte, 12))
	if err != nil {
		t.Fatal(err)
	}
	thresholds := make([]uint64, 114)
	for i := range thresholds {
		thresholds[i] = uint64(i+1) * 1000
	}
	// A non-quest route without cards lets C46 exercise both the stored
	// experience event and its N35 result independently of random loot.
	return &Session{
		Normal: true, Active: true, Completed: true, Loaded: true, Role: r.ID, Actor: uint16(r.ID), Store: store, Run: "benefit-test",
		Dungeon: catalog.Dungeon{ID: 100005062, Basis: 1, Source: catalog.Script{Cells: []pvf.Token{{Type: 3, Text: "[dungeon type]"}, {Type: 6, Text: "sky of thousand seas normal"}}}},
		Gameplay: &catalog.Gameplay{
			ExperienceThresholds: thresholds,
			Rules: map[string]catalog.Script{
				"n_quest/questparameter.etc": {Cells: []pvf.Token{{Type: 3, Text: "[exp reward table]"}, {Value: 100}, {Value: -1}}},
				"etc/(r)serverparameter.etc": {Cells: []pvf.Token{{Type: 3, Text: "[dungeon difficulty exp bonusrate]"}, {Value: 1}}},
				"etc/sptable.etc":            {Cells: []pvf.Token{{Type: 3, Text: "[sp table]"}, {Value: 1}, {Value: 10}}},
			},
		},
		ExplorerRules: &catalog.ExplorerCatalog{
			ExplorerWalletCatalog: catalog.ExplorerWalletCatalog{MaximumLevel: 2, RateNumerator: 1, RateDenominator: 1, Costs: []uint64{0, 100}},
			Benefits:              map[int]catalog.ExplorerLevelBenefit{1: {ClearExperiencePercent: 10}, 2: {ClearExperiencePercent: 15}},
		},
	}
}

func TestExplorerClearGrantAndReconnect(t *testing.T) {
	s := explorerClearFixture(t)
	ctx := t.Context()
	for i, want := range []uint32{110, 110, 115} {
		if i == 2 {
			s.Run = "another-run"
		}
		s.ResultPackets = nil
		packets, err := s.Settlement(46, make([]byte, 16))
		if err != nil || len(packets) != 3 {
			t.Fatalf("C46 run %d: %v %v", i, packets, err)
		}
		if got := binary.LittleEndian.Uint32(packets[2].Body); got != want {
			t.Fatalf("clear #%d got %d want %d", i, got, want)
		}
	}
	if xp, err := s.Store.TotalExperience(ctx, s.Role); err != nil || xp != 225 {
		t.Fatalf("total=%d %v", xp, err)
	}
}

func TestExplorerClearScopeAndCap(t *testing.T) {
	s := explorerClearFixture(t)
	check := func(sess Session, want uint32) {
		t.Helper()
		got, err := sess.clearWithBenefits(t.Context(), 100)
		if err != nil || got != want {
			t.Fatalf("got %d want %d: %v", got, want, err)
		}
	}
	check(*s, 110)
	for _, exclude := range []func(*Session){
		func(x *Session) { x.ExplorerRules = nil },
		func(x *Session) { x.Normal = false },
		func(x *Session) { x.Odyssey = true },
		func(x *Session) { x.CinematicOnly = true },
		func(x *Session) { x.Dungeon.QuestID = 101 },
		func(x *Session) { x.Dungeon.NoExperience = true },
		func(x *Session) { x.Training = true },
		func(x *Session) { x.Raid = true },
		func(x *Session) { x.Order = &catalog.OrderLootRoll{} },
	} {
		v := *s
		exclude(&v)
		check(v, 100)
	}
	limit := s.Gameplay.ExperienceForLevel(115)
	if _, _, err := s.Store.AddExperience(t.Context(), s.Role, "near-cap", limit-3, nil); err != nil {
		t.Fatal(err)
	}
	check(*s, 3)
	if _, _, err := s.Store.AddExperience(t.Context(), s.Role, "at-cap", 3, nil); err != nil {
		t.Fatal(err)
	}
	check(*s, 0)
	s.ExplorerRules = nil
	check(*s, 100)
}

func TestExplorerGuildAndContractUseBaseOnce(t *testing.T) {
	s := explorerClearFixture(t)
	ctx := t.Context()
	if err := s.Store.OpenQuestsAndWallets(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.CollectGold(ctx, s.Role, "guild-test", 1000); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.FoundGuild(ctx, "local-stage1", s.Role, characters.GuildFoundingPlan{RequestID: "guild", Name: "XP", Fee: 100, PermitApproved: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.GuildProgressRules = &catalog.GuildProgressRules{Benefits: map[uint32]catalog.GuildBenefitRule{
		1: {NPC: 400001061, MinLevel: 1, Type: "dungeon exp increase", Params: []int{20}},
	}}
	const template = 10420000
	if err := s.Store.OpenShopContracts(ctx, catalog.ShopContracts{GrowthPercent: 30, ByItem: map[uint32]catalog.ShopContract{template: {Type: catalog.ContractGrowth, Seconds: 3600}}}); err != nil {
		t.Fatal(err)
	}
	item, err := s.Store.GrantBagItem(ctx, s.Role, "contract", template, 1, 1, "[booster]")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Store.UseBagContract(ctx, s.Role, item.Slot, template); err != nil {
		t.Fatal(err)
	}
	if gain, err := s.clearWithBenefits(ctx, 100); err != nil || gain != 160 {
		t.Fatalf("base 100 + explorer 10 + guild 20 + contract 30, got %v (%v)", gain, err)
	}
	s.ExplorerRules = nil
	if gain, err := s.clearWithBenefits(ctx, 100); err != nil || gain != 150 {
		t.Fatalf("legacy guild + contract changed: %v (%v)", gain, err)
	}
}
