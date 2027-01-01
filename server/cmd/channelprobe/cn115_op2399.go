package main

import (
	"context"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2399, paradoxHunt) }

func paradoxHunt(env compatOpEnv) error {
	if !paradoxGuard(env, 2399, []int{21, 29}) {
		return nil
	}
	st, role, err := paradoxState(env)
	if err != nil {
		paradoxNotice(env, "讨伐角色数据暂不可用。")
		return env.send(1, 2399, []byte{0, 22, 0})
	}
	mode := gamewire.ParadoxRelicSlot(env.plain)
	fame := paradoxFame(env, role)
	fail := func(notice string) error {
		paradoxNotice(env, notice)
		return env.send(1, 2399, []byte{0, 22, 0})
	}
	if paradoxQuota(st) <= 0 {
		return fail("今日讨伐次数已用尽。")
	}
	if fame < catalog.ParadoxHuntFame {
		return fail(fmt.Sprintf("讨伐要求名望 %d,当前 %d。", catalog.ParadoxHuntFame, fame))
	}
	// 对照 C# Cn110ParadoxBattlesR26.Hunt:名望达标后按 HuntRule.Fatigue(16)扣疲劳,
	// 疲劳不足时拒绝且不发奖励。
	huntDay := st.HuntDay
	if huntDay == "" {
		huntDay = characters.ParadoxDayKey(time.Now())
	}
	if used, _, charged, ferr := env.store.SpendFatigue(context.Background(), role,
		fmt.Sprintf("paradox-hunt:%s:%d", huntDay, st.HuntCount), uint16(catalog.ParadoxHuntFatigue)); ferr != nil {
		return fail(fmt.Sprintf("讨伐需要 %d 点疲劳。", catalog.ParadoxHuntFatigue))
	} else if charged && env.role != nil {
		env.role.FatigueUsed = used
	}
	origin := fmt.Sprintf("paradox-hunt:%d:%d:%d", role, time.Now().UnixNano(), st.HuntCount)
	if _, gerr := env.store.GrantBagItem(context.Background(), role, origin, catalog.ParadoxHuntItem, 1, 0, "[booster]"); gerr != nil && env.event != nil {
		env.event(map[string]any{"kind": "paradox_hunt_grant_error", "error": gerr.Error()})
	}
	st.HuntCount++
	if err := env.store.ParadoxSave(context.Background(), role, st); err != nil {
		return fail("迷宫讨伐暂不可用，请稍后重试。")
	}
	notice := fmt.Sprintf("1+1 讨伐完成，基础奖励 %d ×1。", catalog.ParadoxHuntItem)
	env.log("paradox_hunt", map[string]any{"mode": mode, "fame": fame, "quota": paradoxQuota(st)})
	if err := env.send(1, 2399, []byte{1, 0, 0, 0, 0, mode}); err != nil {
		return err
	}
	_ = env.send(0, 2842, gamewire.ParadoxHuntInfo(paradoxQuota(st)))
	_ = env.send(0, 2843, gamewire.ParadoxHuntReward(catalog.ParadoxHuntItem, 1))
	paradoxNotice(env, notice)
	return nil
}
