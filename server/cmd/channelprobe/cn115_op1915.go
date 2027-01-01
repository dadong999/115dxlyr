package main

import (
	"context"
	"time"
)

func init() { registerCn115Proto(1915, dnlGather) }

// dnlGather mirrors Cn115DnlGatherHandler (C1915):u8 a + u8 b + 6B 0。
// 本波内同一模板点位只能采一次;重复点击仍回 ACK 但奖励数为 0 且不入包。
func dnlGather(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 21 || len(env.plain) < 2 {
		return nil
	}
	a, b := env.plain[0], env.plain[1]
	ctx := context.Background()
	fresh := true
	if dnlGatherTemplateSlots[a] {
		wave, err := env.store.DnlNextGatherWave(ctx, time.Now().Unix(), dnlGatherRespawnSec)
		if err != nil {
			return nil
		}
		fresh, err = env.store.DnlConsumeGatherSlot(ctx, env.role.ID, wave, a)
		if err != nil {
			return nil
		}
	}
	if !fresh {
		env.log("dnl_gather_repeat", map[string]any{"slot": a})
		if err := env.send(1, 1915, []byte{1, a, b, 0}); err != nil {
			return err
		}
		return dnlSendMaterialBag(env)
	}
	known := int(a) < len(dnlGatherRewardItemIDs)
	rewardCount := byte(0)
	if known {
		rewardCount = 1
	}
	if err := env.send(1, 1915, []byte{1, a, b, rewardCount}); err != nil {
		return err
	}
	if !known {
		env.log("dnl_gather_no_reward", map[string]any{"slot": a})
		return nil
	}
	itemID := dnlGatherRewardItemIDs[a]
	total, err := env.store.DnlMaterialBagAdd(ctx, itemID, 1)
	if err != nil {
		return nil
	}
	env.log("dnl_gather_ok", map[string]any{"slot": a, "item": itemID, "total": total})
	return dnlSendMaterialBag(env)
}
