package main

import (
	"context"
	"fmt"
	"time"
)

func init() { registerCn115Proto(1916, dnlDailyMissionClaim) }

// dnlDailyMissionClaim mirrors Cn115DnlDailyMissionHandler (C1916) +
// DungeonLifeStateCn115.TryClaimDailyMissionAsync:u8 missionKey。
//
// 命中当日任务且当前进度 >= 1 时把该任务置为 255(已领取),回 S1916 {1},
// 发奖励(对齐 C# 回退分支:生活印章 +50),最后重推 CN2076 列表。
func dnlDailyMissionClaim(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 21 || len(env.plain) < 1 {
		return nil
	}
	key := env.plain[0]
	ctx := context.Background()
	period := dnlPeriod6h(time.Now())
	keys, states, err := env.store.DnlMissions(ctx, env.role.ID, period, func() ([3]uint32, [3]int, error) {
		return dnlRollDailyMissions(period)
	})
	if err != nil {
		env.log("dnl_daily_mission_error", map[string]any{"error": err.Error()})
		return nil
	}
	claimed := false
	for i := 0; i < 3; i++ {
		if byte(keys[i]) == key && states[i] < 255 && states[i] >= 1 {
			states[i] = 255
			claimed = true
			break
		}
	}
	if claimed {
		if err = env.store.DnlSaveMissions(ctx, env.role.ID, period, keys, states); err != nil {
			env.log("dnl_daily_mission_save_error", map[string]any{"error": err.Error()})
			claimed = false
		}
	}
	ack := byte(0)
	if claimed {
		ack = 1
	}
	if err = env.send(1, 1916, []byte{ack}); err != nil {
		return err
	}
	if claimed {
		// C# 先尝试把「装有生活印章(50个)的礼袋」10335324 放进普通背包;
		// 放不下(背包满/物品定义缺失)时回退直接加 50 生活印章。
		boxed := false
		origin := fmt.Sprintf("dnl-daily-q:%d:%d", env.role.ID, time.Now().UnixNano())
		if dnlGrantBagReward(env, origin, dnlDailyMissionBoxItem, 1) {
			boxed = true
			_ = dnlSendBags(env)
		}
		if !boxed {
			cur, err := env.store.DnlSealBalance(ctx, env.role.ID)
			if err == nil {
				next := cur + dnlDailyMissionSealReward
				if err = env.store.DnlSetSealBalance(ctx, env.role.ID, next); err == nil {
					if err = dnlSendSeal(env, next); err != nil {
						return err
					}
				}
			}
		}
	}
	env.log("dnl_daily_mission_claim", map[string]any{"key": key, "claimed": claimed})
	return dnlSendDailyMissions(env, keys, states)
}
