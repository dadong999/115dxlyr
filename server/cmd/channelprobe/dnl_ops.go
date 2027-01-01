package main

import (
	"context"

	"math/rand"
	"time"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// 家园(Dungeon and Life, DNL)协议处理。对照 C# 参考实现(家园完整修复交付包
// v1.5.0):DungeonLifeStateCn115 + Cn115Dnl*Handler。
//
// 本文件当前覆盖第一批操作码:
//   1908 NPC 问候/对话进度  1911 材料袋拖拽换位  1912 材料仓库升级
//   1916 每日任务领取       1917 NPC 衣柜换装     1928 新手教程进度保存
// 其余家园操作码(1910/1913/1914/1915/1922/1924/1925/1926/1927)在后续批次补齐。

// dnlMainNpcIDs 是家园常驻可送礼主 NPC(阿伊 400001302 .. Fine 400001310)。
// C# SendNpcListAsync 无条件把它们并入 NPC 列表,即使没有对话记录。
var dnlMainNpcIDs = []uint32{
	400001302, 400001303, 400001304, 400001305, 400001306,
	400001307, 400001308, 400001309, 400001310,
}

// dnlDailyGiftLimit 对应 Cn115DnlClothes/DungeonLifeStateCn115 的默认每日送礼上限。
const dnlDailyGiftLimit = 20

// dnlDailyMissionSealReward 是完成一个每日任务的生活印章奖励(50)。
const dnlDailyMissionSealReward uint32 = 50

// dnlPeriod6h 返回家园/访客/任务使用的日界周期 key:本地时间减 6 小时后取日期,
// 即每天 06:00 换日(对照 C# DateTime.Now.AddHours(-6).ToString("yyyyMMdd"))。
func dnlPeriod6h(now time.Time) string {
	return now.Add(-6 * time.Hour).Format("20060102")
}

// dnlDay 返回送礼次数统计用的本地日期(yyyymmdd)。
func dnlDay(now time.Time) string {
	return now.Format("20060102")
}

// ---------------------------------------------------------------------------
// 访客池(17 位)与 normal 委托链
// ---------------------------------------------------------------------------

type dnlVisitorEntry struct {
	MinLevel uint32
	NpcID    uint32
	Name     string
	Quests   []uint32
}

// dnlVisitorPool 对照 C# DailyVisitorPool:按富饶之泉等级解锁的 17 位随机访客。
var dnlVisitorPool = []dnlVisitorEntry{
	{1, 400001318, "加文", []uint32{15353, 15354, 15355}},
	{1, 400001371, "红鼻蛙", []uint32{15356, 15357, 15358}},
	{1, 400001370, "阿飘", []uint32{15359, 15360, 15361}},
	{1, 400001353, "白雪怪盗", []uint32{15371, 15372, 15373}},
	{1, 400001360, "名侦探亚伦", []uint32{15368, 15369, 15370}},
	{1, 400001367, "玛德琳", []uint32{15374, 15375, 15376}},
	{4, 400001355, "绿叶精灵", []uint32{15389, 15390, 15391}},
	{4, 400001356, "春花精灵", []uint32{15395, 15396, 15397}},
	{4, 400001364, "爱心喵", []uint32{15386, 15387, 15388}},
	{8, 400001372, "逃亡者素娜", []uint32{15377, 15378, 15379}},
	{8, 400001315, "奥古斯特", []uint32{15392, 15393, 15394}},
	{8, 400001357, "混沌魔王卡奥斯", []uint32{15383, 15384, 15385}},
	{11, 400001377, "哥布林弟弟", []uint32{15365, 15366, 15367}},
	{11, 400001369, "哥布林夫人", []uint32{15362, 15363, 15364}},
	{11, 400001373, "秘密探索者", []uint32{15438, 15439, 15440}},
	{11, 400001375, "真理探索者", []uint32{15435, 15436, 15437}},
	{16, 400001365, "最强兔子", []uint32{15380, 15381, 15382}},
}

// dnlVisitorChains 对照 C# VisitorNormalChains:各访客的 normal 委托链(154xx)。
var dnlVisitorChains = map[uint32][]uint32{
	400001318: {15453, 15454, 15455},
	400001371: {15456, 15457, 15458},
	400001370: {15459, 15460, 15461},
	400001353: {15471, 15472, 15473},
	400001360: {15468, 15469, 15470},
	400001367: {15474},
	400001355: {15489, 15490, 15491},
	400001356: {15495, 15496, 15497},
	400001364: {15486, 15487, 15488},
	400001372: {15477, 15478, 15479},
	400001315: {15492, 15493, 15494},
	400001357: {15483, 15484, 15485},
	400001377: {15465, 15466, 15467},
	400001369: {15462, 15463},
	400001373: {15419, 15420, 15421},
	400001375: {15416, 15417, 15418},
	400001365: {15480, 15481, 15482},
}

// dnlSecretShopPool 对照 C# GetSecretShopPool:按档案馆等级取神秘商店货架池。
func dnlSecretShopPool(archiveLv uint32) []uint32 {
	switch archiveLv {
	case 1:
		return []uint32{100000625, 100000626, 100000627, 100000628}
	case 2:
		return []uint32{100000635, 100000636, 100000637, 100000638, 100000639, 100000640, 100000641, 100000642, 100000643, 100000644}
	case 3:
		return []uint32{100000645, 100000646, 100000647, 100000648, 100000649, 100000650, 100000651, 100000652, 100000653, 100000654}
	default:
		return []uint32{100000655, 100000656, 100000657, 100000658, 100000659, 100000660, 100000661, 100000662, 100000663, 100000664}
	}
}

// ---------------------------------------------------------------------------
// 分发
// ---------------------------------------------------------------------------

// dnlOpsDispatch 保留兼容:家园协议已按一协议一文件注册到 cn115_opNNN.go。
func dnlOpsDispatch(env compatOpEnv) (bool, error) {
	return cn115ProtoDispatch(env)
}

func dnlReady(env compatOpEnv) bool {
	return env.store != nil && env.role != nil && env.role.ID > 0 && env.send != nil
}

// ---------------------------------------------------------------------------
// 通知下发
// ---------------------------------------------------------------------------

// dnlSendSeal 推 CN2078 生活印章余额。
func dnlSendSeal(env compatOpEnv, balance uint32) error {
	return env.send(0, gamewire.DnlSealBalance, gamewire.DnlSealBalanceBody(balance))
}

// dnlSendMaterialBag 推 CN2086 家园材料袋(bagType=1,满档 240 格)。
func dnlSendMaterialBag(env compatOpEnv) error {
	items, err := env.store.DnlMaterialBagOrdered(context.Background(), env.role.ID)
	if err != nil {
		return nil
	}
	slots := make([]gamewire.DnlBagSlot, 0, len(items))
	for i, it := range items {
		if i >= gamewire.DnlMaterialBagCap {
			break
		}
		slots = append(slots, gamewire.DnlBagSlot{ItemID: it.ItemID, Slot: byte(i), Count: it.Count})
	}
	return env.send(0, gamewire.DnlMaterialBag, gamewire.DnlMaterialBagBody(gamewire.DnlBagTypeMaterial, gamewire.DnlMaterialBagFlag, slots))
}

// dnlSendNpcList 推 CN2074 NPC 列表 + CN2075 增量刷新(同 body)。
// 对照 C# SendNpcListAsync:法茵排首位;每条含送礼/好感/委托/神秘商店/衣柜/对话进度。
func dnlSendNpcList(env compatOpEnv) error {
	role := env.roleID()
	if role <= 0 {
		return nil
	}
	ctx := context.Background()
	now := time.Now()
	state, err := env.store.DnlState(ctx, role)
	if err != nil {
		return nil
	}
	// 摆放引导(step>=6)完成后阿伊引导对话自动补到 59,解锁建筑菜单与生活日志。
	if state.TutorialStep >= 6 {
		if _, err = env.store.DnlSaveDialogueProgress(ctx, role, 400001302, 59); err != nil {
			return nil
		}
	}
	dialogue, err := env.store.DnlDialogueRows(ctx, role)
	if err != nil {
		return nil
	}
	rows := map[uint32]byte{}
	for npc, progress := range dialogue {
		rows[npc] = progress
	}
	for _, npc := range dnlMainNpcIDs {
		if _, ok := rows[npc]; !ok {
			rows[npc] = 0
		}
	}
	favored, err := env.store.DnlFavoredNPCs(ctx, role)
	if err == nil {
		for _, npc := range favored {
			if _, ok := rows[npc]; !ok {
				rows[npc] = 0
			}
		}
	}
	if len(rows) == 0 || len(rows) > 200 {
		return nil
	}
	keys := make([]uint32, 0, len(rows))
	for npc := range rows {
		keys = append(keys, npc)
	}
	// 法茵(400001307)排首位,其余按 npcId 升序(与 C# OrderByDescending(法茵) + SortedDictionary 一致)。
	sortUint32s(keys)
	ordered := make([]uint32, 0, len(keys))
	for _, npc := range keys {
		if npc == gamewire.DnlNpcFaynID {
			ordered = append(ordered, npc)
		}
	}
	for _, npc := range keys {
		if npc != gamewire.DnlNpcFaynID {
			ordered = append(ordered, npc)
		}
	}
	day := dnlDay(now)
	nowUnix := uint32(now.Unix())
	out := make([]gamewire.DnlNpcRow, 0, len(ordered))
	for _, npc := range ordered {
		row := gamewire.DnlNpcRow{NpcID: npc, Progress: rows[npc]}
		count, _ := env.store.DnlTodayGiftCount(ctx, role, npc, day)
		remaining := dnlDailyGiftLimit - count
		if remaining < 0 {
			remaining = 0
		}
		row.GiftExhausted = remaining <= 0
		favor, _ := env.store.DnlNpcFavor(ctx, role, npc)
		if favor > 200 {
			favor = 200
		}
		row.Favor = uint16(favor)
		if start, end, ok, err := env.store.DnlCommission(ctx, role, npc); err == nil && ok {
			row.CommissionKind = 1
			if nowUnix >= end {
				row.CommissionKind = 2
			}
			row.CommissionFrom, row.CommissionTo = start, end
		}
		if npc == gamewire.DnlNpcFaynID {
			row.ShopFlag = 5
			archiveLv, _ := env.store.DnlArchiveBuildLevel(ctx, role)
			shopID, err := env.store.DnlSecretShop(ctx, role, dnlSecretShopPool(archiveLv), rand.Intn)
			if err == nil {
				row.SecretShopID = shopID
			}
		} else if characters.DnlClothesNPCIndex(npc) >= 0 {
			wearing, unlocked, err := env.store.DnlClosetState(ctx, role, npc)
			if err == nil {
				row.Wearing = wearing
				row.Unlocked = unlocked
			}
		}
		out = append(out, row)
	}
	body, err := gamewire.DnlNpcListBody(out)
	if err != nil {
		return nil
	}
	if err = env.send(0, gamewire.DnlNpcListNotify, body); err != nil {
		return err
	}
	return env.send(0, gamewire.DnlNpcSyncNotify, body)
}

func sortUint32s(v []uint32) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j] < v[j-1]; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}

// dnlSendDailyVisitor 推 CN2084 当日随机访客(NPC + 访问委托)。
func dnlSendDailyVisitor(env compatOpEnv) error {
	role := env.roleID()
	if role <= 0 {
		return nil
	}
	ctx := context.Background()
	now := time.Now()
	period := dnlPeriod6h(now)
	townLv, err := env.store.DnlTownLevel(ctx, role)
	if err != nil {
		return nil
	}
	savedPeriod, savedNpc, savedQuest, savedOK, _ := env.store.DnlVisitor(ctx, role)
	var pool []dnlVisitorEntry
	for _, v := range dnlVisitorPool {
		if townLv >= v.MinLevel {
			pool = append(pool, v)
		}
	}
	if len(pool) == 0 {
		for _, v := range dnlVisitorPool {
			if v.MinLevel <= 1 {
				pool = append(pool, v)
			}
		}
	}
	if len(pool) == 0 {
		return nil
	}
	var chosen dnlVisitorEntry
	var questID uint32
	reuse := false
	if savedOK && savedPeriod == period {
		for _, v := range pool {
			if v.NpcID == savedNpc {
				chosen, reuse = v, true
				break
			}
		}
	}
	if reuse {
		questID = savedQuest
		valid := false
		for _, q := range chosen.Quests {
			if q == savedQuest {
				valid = true
				break
			}
		}
		if !valid || questID == 0 {
			questID = chosen.Quests[rand.Intn(len(chosen.Quests))]
		}
	} else {
		candidates := pool
		if len(pool) > 1 && savedNpc != 0 {
			var filtered []dnlVisitorEntry
			for _, v := range pool {
				if v.NpcID != savedNpc {
					filtered = append(filtered, v)
				}
			}
			if len(filtered) > 0 {
				candidates = filtered
			}
		}
		chosen = candidates[rand.Intn(len(candidates))]
		var qc []uint32
		for _, q := range chosen.Quests {
			if q != savedQuest {
				qc = append(qc, q)
			}
		}
		if len(qc) == 0 {
			qc = chosen.Quests
		}
		questID = qc[rand.Intn(len(qc))]
		_ = env.store.DnlSaveVisitor(ctx, role, period, chosen.NpcID, questID)
	}
	// CN2084 的第二个 u32 是"访问委托任务"(normal 委托链),不是随机访客池里的 Request 任务。
	normalQuest := dnlResolveNextNormalQuest(env, role, period, chosen.NpcID)
	return env.send(0, gamewire.DnlDailyVisitor, gamewire.DnlDailyVisitorBody(chosen.NpcID, normalQuest))
}

// dnlResolveNextNormalQuest 对照 C# ResolveNextNormalQuest:返回访客 normal 委托链
// 中当日尚未完成的第一个任务;整条链完成则回 0(不回退链首)。
func dnlResolveNextNormalQuest(env compatOpEnv, role int64, period string, npcID uint32) uint32 {
	chain, ok := dnlVisitorChains[npcID]
	if !ok || len(chain) == 0 {
		return 0
	}
	done, err := env.store.DnlVisitorDone(context.Background(), role, period)
	if err != nil {
		return chain[0]
	}
	for _, q := range chain {
		if !done[q] {
			return q
		}
	}
	return 0
}

// dnlSendDailyMissions 推 CN2076 每日任务列表。
func dnlSendDailyMissions(env compatOpEnv, keys [3]uint32, states [3]int) error {
	return env.send(0, gamewire.DnlDailyMission, gamewire.DnlDailyMissionBody(keys, states))
}

// dnlRollDailyMissions 对照 C# GetOrRollDailyMissions 的抽取:以周期字符串为种子,
// 从收获类任务 20..31 里确定性抽 3 个不重复 key,初始进度 0。
func dnlRollDailyMissions(period string) ([3]uint32, [3]int, error) {
	var keys [3]uint32
	var states [3]int
	seed := 0
	for _, c := range []byte(period) {
		seed = seed*31 + int(c)
	}
	r := rand.New(rand.NewSource(int64(seed)))
	pool := make([]uint32, 0, 12)
	for k := uint32(20); k <= 31; k++ {
		pool = append(pool, k)
	}
	for i := 0; i < 3; i++ {
		pick := r.Intn(len(pool))
		keys[i] = pool[pick]
		pool = append(pool[:pick], pool[pick+1:]...)
	}
	return keys, states, nil
}

// ---------------------------------------------------------------------------
// 请求处理
// ---------------------------------------------------------------------------

// 供日志与调试引用的常量表(对照 C# Cn115DnlStorageUpgradeHandler)。
var dnlStorageRowCaps = []int{24, 32, 40, 48, 56, 64, 72, 240}
var dnlStorageRowCosts = []int{500, 1500, 2500, 3500, 4500, 5500, 6500, 7500}
