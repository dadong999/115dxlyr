package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

// seasonClearOutcome567 是一次副本/攻坚战通关折算的每周迷雾誓约经验。
type seasonClearOutcome567 struct {
	Applied    bool
	SourceID   uint32
	SourceType uint32
	Base       uint32
	Ratio      uint32
	Gain       uint32
	Experience uint32
}

// seasonRaidDifficulty567 对照 C# ServerComposition 的难度字符串映射。
func seasonRaidDifficulty567(difficulty string) byte {
	switch strings.ToLower(strings.TrimSpace(difficulty)) {
	case "normal", "solo":
		return 0
	case "expert", "hard":
		return 1
	case "single", "master":
		return 2
	case "king", "match":
		return 3
	default:
		return 0
	}
}

// seasonDungeonClear567 对应 C# Cn115Season.OnDungeonClear:普通/高级/终末
// 副本通关时按 PVF [dungeon categories] 的经验基数与惩罚规则入账每周经验。
func seasonDungeonClear567(ctx context.Context, store *characters.Store, season catalog.OathSeason567, role characters.Role, dungeonID uint32, difficulty byte, runID string, now time.Time) (seasonClearOutcome567, error) {
	category, ok := season.FindDungeon(dungeonID)
	if !ok || category.CsOnly {
		return seasonClearOutcome567{}, nil
	}
	return applySeasonClear567(ctx, store, season, role, "dungeon", dungeonID, difficulty, runID, category, now)
}

// seasonRaidClear567 对应 C# Cn115Season.OnRaidClear:军团/攻坚战按 [raid area]
// 的分类与惩罚规则入账每周经验。
func seasonRaidClear567(ctx context.Context, store *characters.Store, season catalog.OathSeason567, role characters.Role, raidArea uint32, difficulty byte, runID string, now time.Time) (seasonClearOutcome567, error) {
	category, ok := season.FindRaidArea(raidArea)
	if !ok || category.CsOnly {
		return seasonClearOutcome567{}, nil
	}
	return applySeasonClear567(ctx, store, season, role, "raid", raidArea, difficulty, runID, category, now)
}

func applySeasonClear567(ctx context.Context, store *characters.Store, season catalog.OathSeason567, role characters.Role, kind string, sourceID uint32, difficulty byte, runID string, category catalog.OathDungeonCategory567, now time.Time) (seasonClearOutcome567, error) {
	var out seasonClearOutcome567
	sourceType := season.CategorySourceType(category.Type)
	if sourceType == 0 {
		return out, nil
	}
	base := category.ExperienceFor(difficulty)
	if base == 0 {
		return out, nil
	}
	ratio := season.PenaltyRatio(uint32(role.Level), role.Fame, category.PenaltyRule)
	gain := uint64(base) * uint64(ratio) / 100
	if gain == 0 || gain > math.MaxUint32 {
		return out, nil
	}
	if runID == "" {
		runID = fmt.Sprintf("role%d-%d", role.ID, sourceID)
	}
	eventKey := fmt.Sprintf("%s:local-stage1:%s", kind, runID)
	state, applied, err := store.AddSeasonWeek567(ctx, 1, now, role.ID, sourceID, sourceType, difficulty, 1, uint32(gain), 0, ratio, eventKey)
	if err != nil {
		return out, err
	}
	out = seasonClearOutcome567{
		Applied: applied, SourceID: sourceID, SourceType: sourceType,
		Base: base, Ratio: ratio, Gain: uint32(gain), Experience: state.Experience,
	}
	return out, nil
}
