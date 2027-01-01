package main

import (
	"context"
	"errors"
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
	fail := func(notice string) error {
		paradoxNotice(env, notice)
		return env.send(1, 2399, []byte{0, 22, 0})
	}
	if env.role == nil || env.store == nil || len(env.plain) == 0 {
		return fail("讨伐角色数据暂不可用。")
	}
	role := env.roleID()
	mode := gamewire.ParadoxRelicSlot(env.plain)
	fame := paradoxFame(env, role)
	if fame < catalog.ParadoxHuntFame {
		if st, _, err := paradoxState(env); err == nil && paradoxQuota(st) == 0 {
			return fail("今日讨伐次数已用尽。")
		}
		return fail(fmt.Sprintf("讨伐要求名望 %d,当前 %d。", catalog.ParadoxHuntFame, fame))
	}
	operation := fmt.Sprintf("%s:%d", env.session, env.seq)
	result, err := env.store.HuntParadoxOnce(context.Background(), role, operation, env.plain, time.Now())
	if err != nil {
		env.log("paradox_hunt_failed", map[string]any{"error": err.Error()})
		switch {
		case errors.Is(err, characters.ErrParadoxHuntQuota):
			return fail("今日讨伐次数已用尽。")
		case errors.Is(err, characters.ErrFatigueExhausted):
			return fail(fmt.Sprintf("讨伐需要 %d 点疲劳。", catalog.ParadoxHuntFatigue))
		case errors.Is(err, characters.ErrDisjointBagFull):
			return fail("消耗品栏空间不足，请清理后重试。未扣除疲劳和讨伐次数。")
		default:
			return fail("迷宫讨伐暂不可用，请稍后重试。")
		}
	}
	env.role.FatigueUsed = result.FatigueUsed
	left := paradoxQuota(characters.ParadoxState{HuntCount: result.Count})
	env.log("paradox_hunt", map[string]any{"mode": mode, "fame": fame, "quota": left, "replayed": result.Replayed})
	if err = env.send(1, 2399, []byte{1, 0, 0, 0, 0, mode}); err != nil {
		return err
	}
	if err = env.send(0, 2842, gamewire.ParadoxHuntInfo(left)); err != nil {
		return err
	}
	if err = env.send(0, 2843, gamewire.ParadoxHuntReward(catalog.ParadoxHuntItem, 1)); err != nil {
		return err
	}
	if err = cn115PushBags(env); err != nil {
		return err
	}
	if !result.Replayed {
		paradoxNotice(env, fmt.Sprintf("1+1 讨伐完成，基础奖励 %d ×1。", catalog.ParadoxHuntItem))
	}
	return nil
}
