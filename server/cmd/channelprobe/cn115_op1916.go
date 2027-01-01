package main

import (
	"context"
	"time"

	"dnflocal/internal/characters"
)

func init() { registerCn115Proto(1916, dnlDailyMissionClaim) }

// C1916 delivers the daily gift bag, or 50 seals when the bag is full or
// the gift template is unavailable. Publish success only after commit.
func dnlDailyMissionClaim(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 21 || len(env.plain) < 1 {
		return nil
	}
	key := env.plain[0]
	ctx := context.Background()
	period := dnlPeriod6h(time.Now())
	if _, _, err := env.store.DnlMissions(ctx, env.role.ID, period, func() ([3]uint32, [3]int, error) { return dnlRollDailyMissions(period) }); err != nil {
		env.log("dnl_daily_mission_error", map[string]any{"error": err.Error()})
		return env.send(1, 1916, []byte{0})
	}
	var box characters.DisjointGrant
	if env.itemInfo != nil {
		kind, stackable, limit, ok := env.itemInfo(dnlDailyMissionBoxItem)
		if ok && stackable && kind != "" {
			box = characters.DisjointGrant{Template: dnlDailyMissionBoxItem, Count: 1, Kind: kind, StackLimit: limit}
		}
	}
	result, err := env.store.ClaimDnlDailyOnce(ctx, env.role.ID, period, key, box, dnlDailyMissionSealReward)
	if err != nil {
		env.log("dnl_daily_mission_error", map[string]any{"key": key, "error": err.Error()})
	}
	ack := byte(0)
	if result.Claimed {
		ack = 1
	}
	if err = env.send(1, 1916, []byte{ack}); err != nil {
		return err
	}
	if result.Claimed {
		if result.Boxed {
			err = dnlSendBags(env)
		} else {
			err = dnlSendSeal(env, result.Balance)
		}
		if err != nil {
			return err
		}
	}
	env.log("dnl_daily_mission_claim", map[string]any{"key": key, "claimed": result.Claimed, "boxed": result.Boxed})
	keys, states, err := env.store.DnlMissions(ctx, env.role.ID, period, nil)
	if err != nil {
		return err
	}
	return dnlSendDailyMissions(env, keys, states)
}
