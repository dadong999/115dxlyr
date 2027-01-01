package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand"
	"time"
)

func init() { registerCn115Proto(1914, dnlCommission) }

// dnlCommission mirrors Cn115DnlCommissionHandler (C1914):u8 type + u32 npcID + u8 hours。
//
//	type=1 发起委托(未到期不重复扣时/重置);type=2 且已到期则结算:
//	  古德曼(400001308) 结算时加速在田作物生长 40%,不回礼盒;
//	  其它 NPC 发官方 [helper] [reward] 礼盒本体进普通背包(法茵额外重随机神秘商店货架)。
func dnlCommission(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 21 || len(env.plain) < 6 {
		return nil
	}
	reqType := env.plain[0]
	npcID := binary.LittleEndian.Uint32(env.plain[1:5])
	hours := env.plain[5]
	if npcID == 0 {
		return nil
	}
	ctx := context.Background()
	now := uint32(time.Now().Unix())
	start, end, exists, err := env.store.DnlCommission(ctx, env.role.ID, npcID)
	if err != nil {
		return nil
	}

	if reqType == 1 {
		if !exists || now >= end || hours == 0 {
			if hours == 0 {
				hours = 24
			}
			start = now
			end = now + uint32(hours)*3600
			if err = env.store.DnlSetCommission(ctx, env.role.ID, npcID, start, end); err != nil {
				return nil
			}
			exists = true
		}
		env.log("dnl_commission_start", map[string]any{"npc": npcID, "hours": hours, "end": end})
		if err = dnlSendCommissionMode1(env, npcID); err != nil {
			return err
		}
		if err = dnlSendNpcList(env); err != nil {
			return err
		}
		if npcID == dnlNpcGoodmanID {
			// 接取时只登记委托:清掉加速标记,促进成熟在领取时统一结算。
			_ = env.store.DnlClearFarmBoosted(ctx, env.role.ID)
			return dnlSendFarmPlots(env)
		}
		return nil
	}

	if reqType == 2 && exists && now >= end {
		durHours := int((end - start) / 3600)
		if durHours < 1 {
			durHours = 1
		}
		if durHours > 24 {
			durHours = 24
		}
		perNpc := uint32(durHours / 6)
		if perNpc < 1 {
			perNpc = 1
		}
		if perNpc > 4 {
			perNpc = 4
		}
		if npcID == dnlNpcGoodmanID {
			if _, _, ok, err := env.store.DnlConsumeCommission(ctx, env.role.ID, npcID, now); err != nil || !ok {
				return dnlSendNpcList(env)
			}
			_ = env.store.DnlClearFarmBoosted(ctx, env.role.ID)
			matured, _ := env.store.DnlAccelerateFarmGrowth(ctx, env.role.ID, 0.6, now)
			env.log("dnl_commission_claim_goodman", map[string]any{"npc": npcID, "matured": matured})
			if err = dnlSendCommissionMode2(env, npcID, nil); err != nil {
				return err
			}
			return dnlSendFarmPlots(env)
		}

		type grant struct {
			Item  uint32
			Count byte
		}
		var grants []grant
		grantedAny := false
		for _, rid := range dnlCommissionRewardIDs(npcID) {
			if env.itemInfo == nil {
				break
			}
			kind, stackable, stackLimit, ok := env.itemInfo(rid)
			if !ok || !stackable || kind == "" {
				env.log("dnl_commission_reward_skip", map[string]any{"npc": npcID, "item": rid})
				continue
			}
			origin := fmt.Sprintf("dnl-comm:%d:%d:%d:%d", env.role.ID, npcID, rid, time.Now().UnixNano())
			if _, err = env.store.GrantBagItem(ctx, env.role.ID, origin, rid, perNpc, stackLimit, kind); err != nil {
				env.log("dnl_commission_bag_full", map[string]any{"npc": npcID, "item": rid, "error": err.Error()})
				return dnlSendNpcList(env)
			}
			cnt := perNpc
			if cnt > 255 {
				cnt = 255
			}
			grants = append(grants, grant{Item: rid, Count: byte(cnt)})
			grantedAny = true
		}
		if grantedAny {
			_ = dnlSendBags(env)
		}
		if _, _, ok, err := env.store.DnlConsumeCommission(ctx, env.role.ID, npcID, now); err != nil || !ok {
			return dnlSendNpcList(env)
		}
		popup := make([]struct {
			Item  uint32
			Count byte
		}, 0, len(grants))
		for _, g := range grants {
			popup = append(popup, struct {
				Item  uint32
				Count byte
			}{g.Item, g.Count})
		}
		env.log("dnl_commission_claim", map[string]any{"npc": npcID, "per_box": perNpc, "boxes": len(grants)})
		if err = dnlSendCommissionMode2(env, npcID, popup); err != nil {
			return err
		}
		if err = dnlSendMaterialBag(env); err != nil {
			return err
		}
		if npcID == dnlNpcFaynID {
			archiveLv, _ := env.store.DnlArchiveBuildLevel(ctx, env.role.ID)
			_, _ = env.store.DnlRefreshSecretShop(ctx, env.role.ID, dnlSecretShopPool(archiveLv), rand.Intn)
		}
		return dnlSendNpcList(env)
	}

	// 其余请求(如未到期时查询/同步):同步进行中状态与 NPC 列表。
	if exists && now < end {
		if err = dnlSendCommissionMode1(env, npcID); err != nil {
			return err
		}
	}
	return dnlSendNpcList(env)
}
