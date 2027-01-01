package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

func TestSeasonRewardsAndOathAcquisition567(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		path = filepath.Join("..", "..", "catalogs", "cn-permanent", "scripts-conquest.db")
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("requires CN season tables")
	}
	cache, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	season, err := catalog.LoadOathSeason567(cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(season.OathEquipment()) != 12 || season.MaxOathAcquisitions() != 20 {
		t.Fatalf("equipment=%d maxAcq=%d", len(season.OathEquipment()), season.MaxOathAcquisitions())
	}
	for _, stage := range []uint32{40, 60, 80} {
		r, ok := season.LevelReward(stage)
		if !ok || r.BitMask == 0 || r.Item == 0 || r.Count == 0 {
			t.Fatalf("stage %d reward = %+v %v", stage, r, ok)
		}
	}
	reward, _ := season.LevelReward(40)
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "season.db")
	store, err := characters.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.OpenGameplay(ctx); err != nil {
		t.Fatal(err)
	}
	role, err := store.Create(ctx, "SeasonTester", 0, make([]byte, 12))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SeasonState567(ctx); err != nil {
		t.Fatal(err)
	}
	// 未达到阶段等级时拒绝领取。
	if status, err := store.SeasonClaimStage(ctx, role.ID, season, reward, "[booster]", 0); err != nil || status != "level" {
		t.Fatalf("claim below level = %s %v", status, err)
	}
	// 直接写入满经验模拟高等级存档,验证领取、重复领取与誓约获取。
	_ = store.Close()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT OR REPLACE INTO account_season_level(account,season,experience,claimed_rewards,acquisitions,revision) VALUES('local-stage1',1,?,0,0,0)`, season.MaximumXP()); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	store, err = characters.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.OpenGameplay(ctx); err != nil {
		t.Fatal(err)
	}
	if status, err := store.SeasonClaimStage(ctx, role.ID, season, reward, "[booster]", 0); err != nil || status != "applied" {
		t.Fatalf("claim = %s %v", status, err)
	}
	if status, err := store.SeasonClaimStage(ctx, role.ID, season, reward, "[booster]", 0); err != nil || status != "claimed" {
		t.Fatalf("second claim = %s %v", status, err)
	}
	bank, err := store.Items(ctx, role.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundReward := false
	for _, it := range bank {
		if it.Template == reward.Item {
			foundReward = true
		}
	}
	if !foundReward {
		t.Fatalf("stage reward not granted: %+v", bank)
	}
	equip := season.OathEquipment()
	if status, err := store.SeasonAcquireOath(ctx, role.ID, season, equip[0], 0, []byte(role.Name), time.Now().Unix()); err != nil || status != "applied" {
		t.Fatalf("acquire oath = %s %v", status, err)
	}
	if status, err := store.SeasonAcquireOath(ctx, role.ID, season, equip[0], 0, []byte(role.Name), time.Now().Unix()); err != nil || status != "owned" {
		t.Fatalf("acquire duplicate = %s %v", status, err)
	}
	state, err := store.OathProgress567(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if state.Claimed != reward.BitMask || len(state.History) != 1 || state.History[0].ItemID != equip[0] || string(state.History[0].CharacterName) != role.Name {
		t.Fatalf("season progress = %+v", state)
	}
}
