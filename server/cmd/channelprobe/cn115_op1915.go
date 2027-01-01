package main

import (
	"context"
	"errors"
	"time"

	"dnflocal/internal/characters"
)

func init() { registerCn115Proto(1915, dnlGather) }

// C1915: slot, client tag, zero padding. Only nodes present in the home
// layout can award a material, and the ACK reflects the committed result.
func dnlGather(env compatOpEnv) error {
	if !dnlReady(env) || !env.town() || len(env.raw) != 21 || len(env.plain) < 2 || len(env.plain) > 8 {
		return nil
	}
	a, b := env.plain[0], env.plain[1]
	for _, v := range env.plain[2:] {
		if v != 0 {
			return nil
		}
	}
	if !dnlGatherTemplateSlots[a] || int(a) >= len(dnlGatherRewardItemIDs) {
		env.log("dnl_gather_unknown_slot", map[string]any{"slot": a})
		return env.send(1, 1915, []byte{1, a, b, 0})
	}
	ctx := context.Background()
	wave, err := env.store.DnlNextGatherWave(ctx, time.Now().Unix(), dnlGatherRespawnSec)
	fresh := false
	if err == nil {
		fresh, err = env.store.DnlGatherOnce(ctx, env.role.ID, wave, a, dnlGatherRewardItemIDs[a])
	}
	count := byte(0)
	if err != nil {
		env.log("dnl_gather_error", map[string]any{"slot": a, "error": err.Error()})
		if errors.Is(err, characters.ErrDisjointBagFull) {
			if err = dnlRewardNotice(env, "家园材料袋空间不足，清理后可重新采集。"); err != nil {
				return err
			}
		}
	} else if fresh {
		count = 1
		env.log("dnl_gather_ok", map[string]any{"slot": a, "item": dnlGatherRewardItemIDs[a]})
	}
	if err := env.send(1, 1915, []byte{1, a, b, count}); err != nil {
		return err
	}
	return dnlSendMaterialBag(env)
}
