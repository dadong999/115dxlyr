package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

func TestSeasonClear567FromStagedCatalogs(t *testing.T) {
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
	ctx := context.Background()
	store, err := characters.Open(filepath.Join(t.TempDir(), "season-clear.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	role, err := store.Create(ctx, "SeasonClear", 0, make([]byte, 12))
	if err != nil {
		t.Fatal(err)
	}
	role.Level, role.Fame = 115, 300000
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	// 高级副本 100004134:难度 0 基础 4080,规则 2,名望 300000 => 50% => 2040。
	outcome, err := seasonDungeonClear567(ctx, store, season, role, 100004134, 0, "run-dungeon-1", now)
	if err != nil || !outcome.Applied || outcome.SourceType != 2 || outcome.Base != 4080 || outcome.Ratio != 50 || outcome.Gain != 2040 || outcome.Experience != 2040 {
		t.Fatalf("higher dungeon clear = %+v err=%v", outcome, err)
	}
	if outcome, err = seasonDungeonClear567(ctx, store, season, role, 100004134, 0, "run-dungeon-1", now); err != nil || outcome.Applied {
		t.Fatalf("duplicate dungeon clear = %+v err=%v", outcome, err)
	}
	// 攻坚战 14(Diregie):难度 0 基础 11290,规则 1,名望 300000 => 50% => 5645。
	outcome, err = seasonRaidClear567(ctx, store, season, role, 14, 0, "run-raid-1", now)
	if err != nil || !outcome.Applied || outcome.SourceType != 4 || outcome.Base != 11290 || outcome.Ratio != 50 || outcome.Gain != 5645 || outcome.Experience != 7685 {
		t.Fatalf("raid clear = %+v err=%v", outcome, err)
	}
	// 名望超过最后档走默认 1%:11290 * 1 / 100 = 112。
	high := role
	high.Fame = 400000
	outcome, err = seasonRaidClear567(ctx, store, season, high, 14, 0, "run-raid-2", now)
	if err != nil || !outcome.Applied || outcome.Ratio != 1 || outcome.Gain != 112 {
		t.Fatalf("high fame raid clear = %+v err=%v", outcome, err)
	}
	// 未配置的副本不入账;CS 虚拟条目不会被普通副本查到。
	if outcome, err = seasonDungeonClear567(ctx, store, season, role, 999999999, 0, "run-none", now); err != nil || outcome.Applied {
		t.Fatalf("unknown dungeon = %+v err=%v", outcome, err)
	}
	if outcome, err = seasonDungeonClear567(ctx, store, season, role, 100005106, 0, "run-cs", now); err != nil || outcome.Applied {
		t.Fatalf("cs only dungeon = %+v err=%v", outcome, err)
	}
	for in, want := range map[string]byte{"normal": 0, "solo": 0, "hard": 1, "expert": 1, "single": 2, "master": 2, "match": 3, "king": 3, "heroes": 0} {
		if got := seasonRaidDifficulty567(in); got != want {
			t.Fatalf("difficulty %s = %d, want %d", in, got, want)
		}
	}
	progress, err := store.OathProgress567(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	// 两次攻坚战同一来源合并成一行(count=2, XP=5645+112=5757)。
	if progress.XP != 7685+112 || len(progress.Week) != 2 {
		t.Fatalf("season progress = %+v", progress)
	}
	if progress.Week[0].Source != 100004134 || progress.Week[0].Kind != 2 || progress.Week[0].Count != 1 || progress.Week[0].XP != 2040 {
		t.Fatalf("dungeon week row = %+v", progress.Week[0])
	}
	if progress.Week[1].Source != 14 || progress.Week[1].Kind != 4 || progress.Week[1].Count != 2 || progress.Week[1].XP != 5757 {
		t.Fatalf("raid week row = %+v", progress.Week[1])
	}
}
