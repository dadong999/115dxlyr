package main

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand"
	"slices"
	"time"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1914, dnlCommission) }

func dnlRewardNotice(env compatOpEnv, message string) error {
	body, err := gamewire.SystemNotice(uint16(env.role.ID), message)
	if err != nil {
		return err
	}
	return env.send(0, 12, body)
}

// C1914: u8 action + u32 NPC + u8 hours. A start cannot discard an
// unclaimed reward. The duration and grant count come from the saved row.
func dnlCommission(env compatOpEnv) error {
	if !dnlReady(env) || !env.town() || len(env.raw) != 21 || len(env.plain) < 6 || len(env.plain) > 8 {
		return nil
	}
	action := env.plain[0]
	npc := binary.LittleEndian.Uint32(env.plain[1:5])
	hours := env.plain[5]
	if !slices.Contains(dnlMainNpcIDs, npc) {
		return nil
	}
	ctx := context.Background()
	now := uint32(time.Now().Unix())
	role := env.role.ID
	if action == 1 {
		if hours == 0 {
			hours = 24
		}
		if hours > 24 {
			return dnlSendNpcList(env)
		}
		added, err := env.store.DnlBeginCommission(ctx, role, npc, now, now+uint32(hours)*3600)
		if err != nil {
			env.log("dnl_commission_start_error", map[string]any{"npc": npc, "error": err.Error()})
			return dnlSendNpcList(env)
		}
		if added {
			env.log("dnl_commission_start", map[string]any{"npc": npc, "hours": hours})
			if err = dnlSendCommissionMode1(env, npc); err != nil {
				return err
			}
			if err = dnlSendNpcList(env); err != nil {
				return err
			}
			if npc == dnlNpcGoodmanID {
				return dnlSendFarmPlots(env)
			}
			return nil
		}
	}
	start, end, exists, err := env.store.DnlCommission(ctx, role, npc)
	if err != nil || !exists || start >= end {
		return dnlSendNpcList(env)
	}
	if now < end {
		if err = dnlSendCommissionMode1(env, npc); err != nil {
			return err
		}
		return dnlSendNpcList(env)
	}
	if action != 2 {
		return dnlSendNpcList(env)
	}

	count := max(1, min(4, (end-start)/(6*3600)))
	var grants []characters.DisjointGrant
	var shop []uint32
	if npc != dnlNpcGoodmanID {
		for _, item := range dnlCommissionRewardIDs(npc) {
			var kind string
			var stackable, valid bool
			var limit uint32
			if env.itemInfo != nil {
				kind, stackable, limit, valid = env.itemInfo(item)
			}
			if !valid || !stackable || kind == "" {
				env.log("dnl_commission_reward_missing", map[string]any{"npc": npc, "item": item})
				if err = dnlRewardNotice(env, "委托奖励资料不完整，已保留本次委托。"); err != nil {
					return err
				}
				return dnlSendNpcList(env)
			}
			grants = append(grants, characters.DisjointGrant{Template: item, Count: count, Kind: kind, StackLimit: limit})
		}
		if npc == dnlNpcFaynID {
			level, err := env.store.DnlArchiveBuildLevel(ctx, role)
			if err != nil {
				return dnlSendNpcList(env)
			}
			shop = dnlSecretShopPool(level)
			rand.Shuffle(len(shop), func(i, j int) { shop[i], shop[j] = shop[j], shop[i] })
		}
	}

	claimed, err := env.store.DnlClaimCommission(ctx, role, npc, start, end, now, grants, shop)
	if err != nil {
		env.log("dnl_commission_claim_error", map[string]any{"npc": npc, "error": err.Error()})
		message := "委托结算失败，请稍后重试。"
		if errors.Is(err, characters.ErrDisjointBagFull) {
			message = "物品栏空间不足，清理后可重新领取委托奖励。"
		}
		if err = dnlRewardNotice(env, message); err != nil {
			return err
		}
	}
	if !claimed {
		return dnlSendNpcList(env)
	}
	env.log("dnl_commission_claim", map[string]any{"npc": npc, "boxes": len(grants), "per_box": count})
	if len(grants) > 0 {
		if err = dnlSendBags(env); err != nil {
			return err
		}
	}
	popup := make([]struct {
		Item  uint32
		Count byte
	}, len(grants))
	for i, g := range grants {
		popup[i].Item = g.Template
		popup[i].Count = byte(g.Count)
	}
	if err = dnlSendCommissionMode2(env, npc, popup); err != nil {
		return err
	}
	if npc == dnlNpcGoodmanID {
		if err = dnlSendFarmPlots(env); err != nil {
			return err
		}
	} else if err = dnlSendMaterialBag(env); err != nil {
		return err
	}
	return dnlSendNpcList(env)
}
