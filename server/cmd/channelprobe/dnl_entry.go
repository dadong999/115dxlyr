package main

import (
	"context"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// 家园城镇入口。对照 C# 参考实现(家园完整修复交付包 v1.5.0):
//   - Cn115DungeonLife.LoginTown:离线留在家园(136/150)时选角统一回到赛丽亚旅馆 38/1(544,311);
//   - DungeonLifeStateCn115.SendVillageEntryAsync / SendOwnTownAsync / SendVillageLayoutRefreshAsync:
//     进入 38/136/150 与城镇场景就绪(C35)时下发的一批 CN2081/2078/2079/2086/... 初始化包。

// dnlGatherRespawnSeconds 是采集物波次刷新周期(默认 600 秒)。
const dnlGatherRespawnSeconds = 600

// dnlLoginFallbackPosition 是离线留在家园时的登录落点:赛丽亚旅馆 38/1 (544,311)。
var dnlLoginFallbackPosition = characters.Position{Town: 38, Area: 1, X: 544, Y: 311}

// dnlIsHomeTown 对应 C# Cn115DungeonLife.IsHome(town is 136 or 150)。
func dnlIsHomeTown(town uint32) bool {
	return catalog.IsHomeTown(town)
}

// dnlOwnTownParams 从角色存档组装 CN2081 需要的家园状态:
// 泉水(类型 5,排首位)+ 预置三栋小屋与玩家建筑;玩家装饰物件;主题;采集波次与已采点位。
func dnlOwnTownParams(ctx context.Context, store *characters.Store, role int64, now time.Time) gamewire.DnlOwnTownParams {
	var p gamewire.DnlOwnTownParams
	p.Background, p.Tile, p.Weather = 10, 10, 9
	if store == nil || role <= 0 {
		return p
	}
	if bg, tile, weather, err := store.DnlTheme(ctx, role); err == nil {
		p.Background, p.Tile, p.Weather = bg, tile, weather
	}
	// EnsurePrebuildBuildings:补齐三栋官方预置小屋(6/7/8)。
	_ = store.DnlEnsurePrebuildBuildings(ctx, role)
	lx, ly, err := store.DnlLandmarkPos(ctx, role)
	if err != nil {
		lx, ly = 9, 3
	}
	landmarkLv, err := store.DnlTownLevel(ctx, role)
	if err != nil || landmarkLv < 1 {
		landmarkLv = 1
	}
	p.Buildings = append(p.Buildings, gamewire.DnlOwnTownBuilding{Type: 5, X: lx, Y: ly, Level: landmarkLv})
	if buildings, err := store.DnlUserBuildings(ctx, role); err == nil {
		for _, b := range buildings {
			if len(p.Buildings) >= 200 {
				break
			}
			if b.Type == 5 {
				continue
			}
			p.Buildings = append(p.Buildings, gamewire.DnlOwnTownBuilding{Type: b.Type, X: b.X, Y: b.Y, Level: b.Level})
		}
	}
	if decos, err := store.DnlDecorations(ctx, role); err == nil {
		for _, d := range decos {
			p.Decorations = append(p.Decorations, gamewire.DnlOwnTownDecoration{Index: d.Index, X: d.X, Y: d.Y})
		}
	}
	if wave, err := store.DnlNextGatherWave(ctx, now.Unix(), dnlGatherRespawnSeconds); err == nil {
		p.WaveNext = wave
		if collected, err := store.DnlGatherCollected(ctx, role, wave); err == nil {
			p.Collected = collected
		}
	}
	return p
}

// dnlSendOwnTown 推 CN2081 全量家园布局(对照 C# SendOwnTownAsync)。
func dnlSendOwnTown(env compatOpEnv) error {
	if !dnlReady(env) {
		return nil
	}
	params := dnlOwnTownParams(context.Background(), env.store, env.role.ID, time.Now())
	return env.send(0, gamewire.DnlOwnTown, gamewire.DnlOwnTownBody(params))
}

// dnlSendLearnedRecipes 推 CN2087 已学工坊设计图(无已学配方时跳过,与 C# 一致)。
func dnlSendLearnedRecipes(env compatOpEnv) error {
	if !dnlReady(env) {
		return nil
	}
	recipes, err := env.store.DnlLearnedRecipes(context.Background(), env.role.ID)
	if err != nil || len(recipes) == 0 {
		return nil
	}
	return env.send(0, gamewire.DnlLearnedRecipe, gamewire.DnlLearnedRecipesBody(recipes))
}

// dnlSendDailyMissionList 推 CN2076 当日每日任务(按当日周期取/抽 3 个 key)。
func dnlSendDailyMissionList(env compatOpEnv) error {
	if !dnlReady(env) {
		return nil
	}
	ctx := context.Background()
	period := dnlPeriod6h(time.Now())
	keys, states, err := env.store.DnlMissions(ctx, env.role.ID, period, func() ([3]uint32, [3]int, error) {
		return dnlRollDailyMissions(period)
	})
	if err != nil {
		env.log("dnl_entry_missions_error", map[string]any{"error": err.Error()})
		return nil
	}
	return dnlSendDailyMissions(env, keys, states)
}

// dnlSendVillageEntry 对应 C# DungeonLifeStateCn115.SendVillageEntryAsync +
// SendVillageEntryCoreAsync(默认掩码,等价 dnl_send.txt 缺失时的 221..224) +
// SendDnlTutorialSyncAsync:进入家园城镇(或选角落在 38)时下发的初始化包序列。
//
// 顺序严格对照 C# SendVillageEntryCoreAsync(默认掩码) + SendDnlTutorialSyncAsync:
//
//	CN2088 行动点数(US221) → CN2078 生活印章(US222) → CN2081 全量布局(US224)
//	→ CN2079 主题解锁(US223, 延迟到静态模板之后)
//	→ CN2086 材料袋(动态 BuildMaterialBagBody) → CN2086 种子/渔具袋(动态 BuildBag4Body)
//	→ CN2087 已学设计图(有则发) → CN2074+CN2075 NPC 列表(动态) → CN2076 每日任务(动态)
//	→ CN2084 随机访客(SendDnlTutorialSyncAsync) → TutorialStep>=6 时再补一次 CN2074+CN2075
//
// 注意:C# 默认掩码不发 US225(2082 农田)/ US227(2086 空袋 type=2)/(US232 2086 空袋 type=3)/
// US230(2077 进家园状态)/ US231(2084 静态模板)/ US233(2074 静态模板), 其中 2082 改由
// 切图后的 C35 就绪与延迟补发(ScheduleDnlOwnTownDeferredRefreshes)下发。
func dnlSendVillageEntry(env compatOpEnv) error {
	if !dnlReady(env) {
		return nil
	}
	ctx := context.Background()
	role := env.role.ID
	state, err := env.store.DnlState(ctx, role)
	if err != nil {
		env.log("dnl_entry_state_error", map[string]any{"error": err.Error()})
		return nil
	}
	// US221 CN2088 行动点数:默认 88,仅当存在自定义值(PlayPointSet)时覆盖(C# 同义)。
	playPoint := uint32(88)
	if state.PlayPointSet {
		playPoint = state.PlayPoint
	}
	if err = env.send(0, gamewire.DnlPlayPoint, gamewire.DnlPlayPointBody(playPoint)); err != nil {
		return err
	}
	// US222 CN2078 生活印章:按存档余额下发(8 字节,同 US222 模板)。
	if err = dnlSendSeal(env, state.Seal); err != nil {
		return err
	}
	// US224 CN2081 全量布局(建筑/装饰/主题/采集点位)。
	if err = dnlSendOwnTown(env); err != nil {
		return err
	}
	// US223 CN2079 主题解锁清单(延迟段,必须在 2081 之后)。
	tiles, backgrounds, effects, unlockErr := env.store.DnlThemeUnlocks(ctx, role)
	if unlockErr == nil {
		if err = env.send(0, gamewire.DnlUnlockList, gamewire.DnlUnlockBody(tiles, backgrounds, effects)); err != nil {
			return err
		}
	}
	// 动态段:材料袋(bagType=1,满档 flag=8) → 种子/渔具袋(bagType=4) → 已学设计图(有则发)
	// → NPC 列表(2074+2075) → 每日任务(2076) → 随机访客(2084)。
	if err = dnlSendMaterialBag(env); err != nil {
		return err
	}
	if err = dnlSendBag4(env); err != nil {
		return err
	}
	if err = dnlSendLearnedRecipes(env); err != nil {
		return err
	}
	if err = dnlSendNpcList(env); err != nil {
		return err
	}
	if err = dnlSendDailyMissionList(env); err != nil {
		return err
	}
	// SendDnlTutorialSyncAsync:统一改发官方 CN2084 随机访客;摆放引导已完成(step>=6)
	// 时再同步一次 NPC 对话进度(CN2074+CN2075),确保阿伊进度 59 即时下发。
	if err = dnlSendDailyVisitor(env); err != nil {
		return err
	}
	if state.TutorialStep >= 6 {
		return dnlSendNpcList(env)
	}
	return nil
}

// dnlSendVillageRefresh 对应 C# SendVillageEntryOnTownReadyAsync 的补发分支 +
// ScheduleDnlOwnTownDeferredRefreshes:场景就绪 / 切图后固定延迟只重发 CN2081 全量布局
// 与 CN2082 农田地块(与 C# 一致,不附带 NPC 列表)。
func dnlSendVillageRefresh(env compatOpEnv) error {
	if !dnlReady(env) {
		return nil
	}
	if err := dnlSendOwnTown(env); err != nil {
		return err
	}
	return dnlSendFarmPlots(env)
}

// dnlEntryEnv 构造一个用于家园入口下发的 compatOpEnv。
func dnlEntryEnv(store *characters.Store, role *characters.Role, send func(byte, uint16, []byte) error, event func(map[string]any)) compatOpEnv {
	return compatOpEnv{store: store, role: role, send: send, event: event}
}
