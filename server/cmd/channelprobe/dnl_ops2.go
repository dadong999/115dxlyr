package main

import (
	"context"
	"encoding/binary"

	"time"

	"dnflocal/internal/gamewire"
)

// 家园(DNL)第二批操作码:
//   1913 NPC 赠礼   1914 代工委托   1915 野外采集   1925 种田
// 对照 C# 参考实现(家园完整修复交付包 v1.5.0)对应 Handler 与 DungeonLifeStateCn115。

// dnlGatherRewardItemIDs 对照 Cn115DnlGatherHandler.RewardItemIds:
// 首字节 a 为 0 起始的采集物索引(0..14),对应 gatheringobject.cos [gathering info]。
var dnlGatherRewardItemIDs = []uint32{
	10332527, 10332526, 10332528, 10332529, 10332523,
	10332522, 10332525, 10332531, 10332534, 10332537,
	10332532, 10332536, 10332538, 10332535, 10332524,
}

// dnlGatherTemplateSlots 是采集模板(US224 OwnTown 模板)中定义的点位集合:
// C# GetTemplateGatherItems 解析模板得到 7 个 slot(0,1,3,4,5,6,10),
// 只允许采集模板里的点位，同一角色每个点位每波限采一次。
var dnlGatherTemplateSlots = map[byte]bool{0: true, 1: true, 3: true, 4: true, 5: true, 6: true, 10: true}

// dnlGatherRespawnSec 对应 ReadGatherRespawnSeconds 的默认值(600 秒一波)。
const dnlGatherRespawnSec = 600

// dnlSeedInfo 是种子配置:生长秒数、收获数量、收获物 itemId。
type dnlSeedInfo struct {
	GrowSec    uint32
	YieldCount uint32
	CropItemID uint32
}

// dnlFarmSeeds 对照 Cn115DnlFarmHandler.Seeds(PVF dungeonandlifeitem.cos [variables])。
var dnlFarmSeeds = map[uint32]dnlSeedInfo{
	10332626: {300, 1, 10332583},
	10332627: {900, 1, 10332584},
	10332628: {900, 1, 10332585},
	10332629: {720, 1, 10332587},
	10332630: {600, 1, 10332589},
	10332631: {1560, 1, 10332590},
	10332632: {1320, 1, 10332591},
	10332633: {1800, 1, 10332593},
	10332634: {2400, 1, 10332594},
	10332635: {3000, 1, 10332586},
	10332636: {3600, 1, 10332588},
	10332637: {10800, 1, 10332592},
}

// dnlCommissionRewardIDs 对照 Cn115DnlCommissionHandler.GetOfficialRewardIds:
// 委托完成直接发放礼盒道具本体(进普通背包由玩家右键开启)。
func dnlCommissionRewardIDs(npcID uint32) []uint32 {
	switch npcID {
	case 400001302:
		return []uint32{10333705}
	case 400001303:
		return []uint32{10333088, 10334691}
	case 400001304:
		return []uint32{10333706}
	case 400001305:
		return []uint32{10333708}
	case 400001306:
		return []uint32{10333707}
	case 400001307:
		return []uint32{10334070, 10334071, 10334072, 10334073}
	default:
		return []uint32{10333705}
	}
}

const (
	dnlNpcGoodmanID        uint32 = 400001308 // 古德曼:委托结算时加速作物生长
	dnlNpcFaynID           uint32 = gamewire.DnlNpcFaynID
	dnlDailyMissionBoxItem uint32 = 10335324 // 装有生活印章(50个)的礼袋
)

// dnlSendFarmPlots 推 CN2082 农田地块。
func dnlSendFarmPlots(env compatOpEnv) error {
	plots, err := env.store.DnlFarmPlots(context.Background(), env.role.ID)
	if err != nil {
		return nil
	}
	body := make([]gamewire.DnlFarmPlot, 0, len(plots))
	for _, p := range plots {
		if p.SeedItemID == 0 {
			continue
		}
		body = append(body, gamewire.DnlFarmPlot{PlotID: p.PlotID, SeedItemID: p.SeedItemID, MatureUnix: p.MatureUnix, Boosted: p.Boosted})
	}
	return env.send(0, gamewire.DnlFarmPlots, gamewire.DnlFarmPlotsBody(body))
}

// dnlSendBag4 推 CN2086 种子/渔具袋(bagType=4,flag=0)。
func dnlSendBag4(env compatOpEnv) error {
	items, err := env.store.DnlBag4List(context.Background(), env.role.ID)
	if err != nil {
		return nil
	}
	slots := make([]gamewire.DnlBagSlot, 0, len(items))
	for i, it := range items {
		if i > 254 {
			break
		}
		slots = append(slots, gamewire.DnlBagSlot{ItemID: it.ItemID, Slot: 0, Count: it.Count})
	}
	return env.send(0, gamewire.DnlMaterialBag, gamewire.DnlMaterialBagBody(gamewire.DnlBagTypeSeed, 0, slots))
}

// dnlSendBags 推 CN0/13 主背包快照(对应 C# inventory.SendBagsAsync)。
func dnlSendBags(env compatOpEnv) error {
	items, err := env.store.Items(context.Background(), env.role.ID)
	if err != nil {
		env.log("dnl_bag_snapshot_error", map[string]any{"error": err.Error()})
		return nil
	}
	gold, err := env.store.Gold(context.Background(), env.role.ID)
	if err != nil {
		env.log("dnl_bag_snapshot_gold_error", map[string]any{"error": err.Error()})
		return nil
	}
	return env.send(0, 13, gamewire.MainInventorySnapshot(items, gold))
}

// dnlGrantBagReward 在普通背包里发放一个可堆叠奖励(对应 C# Cn115StackGrantPlanner.Plan + ApplyCardReward)。
// 物品定义未知或非可堆叠时返回 ok=false(调用方按 C# 跳过该奖励)。
func dnlGrantBagReward(env compatOpEnv, origin string, itemID, count uint32) bool {
	if env.itemInfo == nil || itemID == 0 || count == 0 {
		return false
	}
	kind, stackable, stackLimit, ok := env.itemInfo(itemID)
	if !ok || !stackable || kind == "" {
		return false
	}
	if _, err := env.store.GrantBagItem(context.Background(), env.role.ID, origin, itemID, count, stackLimit, kind); err != nil {
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// 1913 NPC 赠礼
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// 1915 野外采集
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// 1914 代工委托
// ---------------------------------------------------------------------------

// dnlSendCommissionMode1 发 S1914 8 字节: [1, 1, u32 npcID, 0, 0]。
func dnlSendCommissionMode1(env compatOpEnv, npcID uint32) error {
	body := make([]byte, 8)
	body[0] = 1
	body[1] = 1
	binary.LittleEndian.PutUint32(body[2:6], npcID)
	return env.send(1, 1914, body)
}

// dnlSendCommissionMode2 发 S1914 结算/礼盒弹窗:
// [1, 2, u32 npcID, 0, u8 cnt, cnt×(u32 item, u8 count)]。
func dnlSendCommissionMode2(env compatOpEnv, npcID uint32, items []struct {
	Item  uint32
	Count byte
}) error {
	body := make([]byte, 8+len(items)*5)
	body[0] = 1
	body[1] = 2
	binary.LittleEndian.PutUint32(body[2:6], npcID)
	body[6] = 0
	if len(items) > 255 {
		items = items[:255]
	}
	body[7] = byte(len(items))
	p := 8
	for _, it := range items {
		binary.LittleEndian.PutUint32(body[p:p+4], it.Item)
		body[p+4] = it.Count
		p += 5
	}
	return env.send(1, 1914, body)
}

// ---------------------------------------------------------------------------
// 1925 种田
// ---------------------------------------------------------------------------

// dnlFarmAck 发 S1925 单字节状态。
func dnlFarmAck(env compatOpEnv, status byte) error {
	return env.send(1, 1925, []byte{status})
}

// dnlFarmHarvested 对照 OnDnlCropHarvestedAsync:收获推进对应收获物每日任务进度(0→1)并推 CN2076。
func dnlFarmHarvested(env compatOpEnv, cropItemID uint32) error {
	ctx := context.Background()
	period := dnlPeriod6h(time.Now())
	keys, states, err := env.store.DnlMissions(ctx, env.role.ID, period, func() ([3]uint32, [3]int, error) {
		return dnlRollDailyMissions(period)
	})
	if err != nil {
		return nil
	}
	updated := false
	for i := 0; i < 3; i++ {
		// missions.cos 收获类任务 index 20..31 对应收获物 10332583..10332594。
		if 10332563+keys[i] == cropItemID && states[i] < 1 {
			states[i] = 1
			updated = true
		}
	}
	if !updated {
		return nil
	}
	if err = env.store.DnlSaveMissions(ctx, env.role.ID, period, keys, states); err != nil {
		return nil
	}
	return dnlSendDailyMissions(env, keys, states)
}
