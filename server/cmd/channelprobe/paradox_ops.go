package main

import (
	"context"
	"fmt"
	"time"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

const paradoxHuntDailyQuota = characters.ParadoxHuntDailyQuota

// paradoxOpsDispatch 保留兼容(测试直接调用):悖论迷宫协议已按一协议一文件注册。
func paradoxOpsDispatch(env compatOpEnv) (bool, error) {
	return cn115OpsDispatch(env)
}

func paradoxNotice(env compatOpEnv, text string) {
	if env.send == nil || text == "" {
		return
	}
	if body, err := gamewire.OrderNotice(text); err == nil {
		_ = env.send(0, 488, body)
	}
}

func paradoxQuota(st characters.ParadoxState) uint32 {
	left := paradoxHuntDailyQuota - st.HuntCount
	if left < 0 {
		return 0
	}
	return uint32(left)
}

func paradoxState(env compatOpEnv) (characters.ParadoxState, int64, error) {
	if env.store == nil || env.role == nil {
		return characters.ParadoxState{}, 0, fmt.Errorf("paradox requires a selected role")
	}
	role := env.roleID()
	st, err := env.store.ParadoxState(context.Background(), role, time.Now())
	return st, role, err
}

// paradoxGuard 对照 C# 的 21/29 字节帧长守卫。
func paradoxGuard(env compatOpEnv, op uint16, accept []int) bool {
	for _, n := range accept {
		if len(env.raw) == n {
			return true
		}
	}
	_ = env.send(1, op, []byte{0, 22, 0})
	return false
}

func paradoxFame(env compatOpEnv, role int64) uint32 {
	if env.role == nil {
		return 0
	}
	items, err := env.store.Items(context.Background(), role)
	if err != nil {
		return 0
	}
	fame, _ := wornFameForRole567(role, items, env.role.Level)
	return fame
}
