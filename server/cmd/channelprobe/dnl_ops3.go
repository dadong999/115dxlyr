package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand"
	"sync"
	"time"

	"dnflocal/internal/characters"
)

// 家园(DNL)第三批操作码:
//   1910 材料仓库 ↔ 普通背包互移   1927 钓鱼
// 对照 C# 参考实现(家园完整修复交付包 v1.5.0)Cn115DnlMoveItemHandler / Cn115DnlFishHandler。

// dnlMoveAck 发 S1910 单字节结果。
func dnlMoveAck(env compatOpEnv, ok bool) error {
	if ok {
		return env.send(1, 1910, []byte{1})
	}
	return env.send(1, 1910, []byte{0})
}

// dnlMoveWarehouseToBag:仓库 -> 背包。先把物品放进普通背包,成功后再扣材料袋,
// 背包放不下时材料袋不动(不丢物品)。
func dnlMoveWarehouseToBag(env compatOpEnv, itemID, want uint32) bool {
	ctx := context.Background()
	bag, err := env.store.DnlMaterialBag(ctx)
	if err != nil {
		return false
	}
	have := bag[itemID]
	if have == 0 {
		return false
	}
	take := have
	if want < take {
		take = want
	}
	origin := fmt.Sprintf("dnl-move:%d:%d:%d", env.role.ID, itemID, time.Now().UnixNano())
	if !dnlGrantBagReward(env, origin, itemID, take) {
		return false
	}
	removed, err := env.store.DnlMaterialBagRemove(ctx, itemID, take)
	if err != nil || removed == 0 {
		return false
	}
	return true
}

// dnlMoveBagToWarehouse:背包 -> 仓库。只允许家园物品段 10332000..10334000。
func dnlMoveBagToWarehouse(env compatOpEnv, srcSlot, want uint32) bool {
	ctx := context.Background()
	items, err := env.store.Items(ctx, env.role.ID)
	if err != nil {
		return false
	}
	var source *characters.Item
	for i := range items {
		if items[i].Space == 0 && uint32(items[i].Slot) == srcSlot {
			source = &items[i]
			break
		}
	}
	if source == nil || source.Quantity == 0 {
		return false
	}
	// 只允许家园材料/家园物品进入家园材料仓库,避免普通装备被误存入。
	if source.Template < 10332000 || source.Template > 10334000 {
		return false
	}
	take := source.Quantity
	if want < take {
		take = want
	}
	if _, err = env.store.ConsumeStackableCount(ctx, env.role.ID, source.Slot, source.Template, take); err != nil {
		return false
	}
	if _, err = env.store.DnlMaterialBagAdd(ctx, source.Template, take); err != nil {
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// 1927 钓鱼
// ---------------------------------------------------------------------------

type dnlFishSession struct {
	CastAtMs     int64
	BaitID       uint32
	RodID        uint32
	TargetFishID uint32
	Rewarded     bool
}

var (
	dnlFishMu       sync.Mutex
	dnlFishSessions = map[int64]*dnlFishSession{}
)

type dnlFishReward struct {
	Bait   uint32
	Item   uint32
	Weight int
}

// dnlFishRewardTable 对照 C# Cn115DnlFishHandler.RewardTable
// (fishingcontent.evt [manual fish reward items] 中 weight>0 的行)。
var dnlFishRewardTable = []dnlFishReward{
	{10332644, 10332595, 5000}, {10332644, 10332596, 5000},
	{10332645, 10332595, 4000}, {10332645, 10332596, 1000}, {10332645, 10332598, 1000}, {10332645, 10332600, 1000}, {10332645, 10332601, 1000}, {10332645, 10332602, 1000}, {10332645, 10332603, 1000},
	{10332646, 10332598, 6000}, {10332646, 10332600, 2000}, {10332646, 10332601, 1000}, {10332646, 10332602, 500}, {10332646, 10332603, 500},
	{10332647, 10332600, 2500}, {10332647, 10332601, 2500}, {10332647, 10332602, 2500}, {10332647, 10332603, 2500},
	{10332648, 10332600, 1000}, {10332648, 10332601, 1000}, {10332648, 10332602, 4000}, {10332648, 10332603, 4000},
	{10332649, 10332602, 5000}, {10332649, 10332603, 5000},
	{10332650, 10332603, 10000},
	{10332644, 10332595, 10000},
	{10332645, 10332595, 5000}, {10332645, 10332596, 5000},
	{10332646, 10332595, 5000}, {10332646, 10332596, 4500}, {10332646, 10332598, 500},
	{10332647, 10332595, 7500}, {10332647, 10332596, 2000}, {10332647, 10332598, 500},
	{10332648, 10332595, 2000}, {10332648, 10332596, 5000}, {10332648, 10332598, 3000},
	{10332649, 10332596, 5000}, {10332649, 10332598, 5000},
	{10332650, 10332598, 10000},
}

// dnlPickFish mirrors PickFish:按鱼饵权重抽目标鱼;该鱼饵无有效行时退回 10332644。
func dnlPickFish(baitID uint32) uint32 {
	total := 0
	for _, r := range dnlFishRewardTable {
		if r.Bait == baitID {
			total += r.Weight
		}
	}
	if total <= 0 {
		baitID = 10332644
		for _, r := range dnlFishRewardTable {
			if r.Bait == baitID {
				total += r.Weight
			}
		}
	}
	if total <= 0 {
		return 10332595
	}
	roll := rand.Intn(total)
	for _, r := range dnlFishRewardTable {
		if r.Bait != baitID {
			continue
		}
		roll -= r.Weight
		if roll < 0 {
			return r.Item
		}
	}
	return 10332595
}

// dnlFishAck 发 S1927: u8 status + u32 v0 + u32 v1 + u32 v2 + 可选 u32 v3。
func dnlFishAck(env compatOpEnv, status byte, v0, v1, v2 uint32, v3 *uint32) error {
	n := 13
	if v3 != nil {
		n += 4
	}
	body := make([]byte, n)
	body[0] = status
	binary.LittleEndian.PutUint32(body[1:5], v0)
	binary.LittleEndian.PutUint32(body[5:9], v1)
	binary.LittleEndian.PutUint32(body[9:13], v2)
	if v3 != nil {
		binary.LittleEndian.PutUint32(body[13:17], *v3)
	}
	return env.send(1, 1927, body)
}

// dnlFishResult 发 S1927 成功结算页(v2=1 时客户端连读两个 u32: 鱼ID + 长度)。
func dnlFishResult(env compatOpEnv, result, itemID, extra uint32) error {
	body := make([]byte, 21)
	body[0] = 1
	binary.LittleEndian.PutUint32(body[1:5], 1)
	binary.LittleEndian.PutUint32(body[5:9], 0)
	binary.LittleEndian.PutUint32(body[9:13], result)
	binary.LittleEndian.PutUint32(body[13:17], itemID)
	binary.LittleEndian.PutUint32(body[17:21], extra)
	return env.send(1, 1927, body)
}
