package main

import (
	"context"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// ---------------------------------------------------------------------------
// 悖论迷宫 (labyrinth of paradox) 原生协议 C2393..C2400。
//
// 对照 C# Cn115QuestAdventure 的 Paradox 分支:
//   2393 打开棋盘 (R1726)      2394 调查信息   2395 揭示格 (R1727)
//   2396 进入节点 (R1752)      2397 刷新 (R1736) 2398 圣物选择
//   2399 讨伐                  2400 快捷区域移动
// 推送: 2839 棋盘投影 / 2840 圣物 / 2842 讨伐配额 / 2845 揭示或快捷 / 488 通知。
// ---------------------------------------------------------------------------

// paradoxHuntDailyQuota 是每日讨伐次数上限(讨伐奖励与名望/疲劳门槛来自
// labyrinthparadox.ctp 的 Maleficent 条目)。
const paradoxHuntDailyQuota = 3

// paradoxOpsDispatch 保留兼容(测试直接调用):悖论迷宫协议已按一协议一文件注册。
func paradoxOpsDispatch(env compatOpEnv) (bool, error) {
	return cn115ProtoDispatch(env)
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

// paradoxSendProjection 对照 C# SendParadoxProjectionSequenceR1748Async:
// 2839 棋盘投影 → 2840 圣物 → 2845 揭示/快捷 → 2842 讨伐配额。
func paradoxSendProjection(env compatOpEnv, st characters.ParadoxState, selector byte, discovery *[2]byte) error {
	if env.send == nil {
		return nil
	}
	if body, err := gamewire.ParadoxBoardProjection(selector, st, 1); err == nil {
		_ = env.send(0, 2839, body)
	}
	if discovery != nil {
		_ = env.send(0, 2845, gamewire.ParadoxDiscovery(discovery[0], discovery[1]))
	} else {
		_ = env.send(0, 2840, gamewire.ParadoxRelicInfo(st.Relic[0], st.Relic[1], st.Relic[2], st.PendingRelic))
		_ = env.send(0, 2845, gamewire.ParadoxShortcutRegions(st.Region, st.Bookmark))
	}
	_ = env.send(0, 2842, gamewire.ParadoxHuntInfo(paradoxQuota(st)))
	return nil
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

func paradoxCellLabel(area, cell int, def catalog.ParadoxCell) string {
	text := def.Type + "/" + def.Detail
	if len(text) <= 48 {
		return text + " "
	}
	return def.Type + " "
}

func paradoxFame(env compatOpEnv, role int64) uint32 {
	if env.role == nil {
		return 0
	}
	items, err := env.store.Items(context.Background(), role)
	if err != nil {
		return 0
	}
	fame, _ := roleFame567(env.store, role, items, env.role.Level)
	return fame
}
