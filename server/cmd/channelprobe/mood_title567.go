package main

import (
	"sort"

	"dnflocal/internal/catalog"
	"dnflocal/internal/gamewire"
)

// 心情登录解锁。对照 C# 分享包(DNF115心情登录解锁修复分享包-20270101):
//   - 选角/城镇初始化后下发 N345 称号成就登录同步(称号簿里奖励心情的任务全部按已完成上报),
//     客户端称号簿模块据此点亮特殊心情;
//   - 下发 CN1545 第 5 页心情列表(已记录解锁 ∪ 10..47,全解锁策略);
//   - C254 选择心情放宽到 MaxMood=47。

const (
	// cn115MoodMax 是 PVF etc/emotionexpressiondata.etc [EMOTION INFO] 定义的心情上限:
	// 1..9 为默认心情,10..47 为特殊心情;0 表示清除选择。
	cn115MoodMax uint16 = 47
	// cn115MoodFreeMin 是第 5 页无条件报告为已解锁的特殊心情下界。
	cn115MoodFreeMin uint16 = 10
)

// titleEmotionRewards 由 main() 在装载脚本目录后装上;空映射保持安全。
var titleEmotionRewards = catalog.EmptyTitleEmotionRewards()

// moodUnlockedMoods 构造第 5 页心情列表:已记录解锁 ∪ 10..47。
func moodUnlockedMoods(env compatOpEnv) []uint16 {
	seen := map[uint16]bool{}
	if env.store != nil {
		unlocked := map[uint16]bool{}
		env.load("mood.unlocked", &unlocked)
		for mood := range unlocked {
			if mood > 0 {
				seen[mood] = true
			}
		}
	}
	for mood := cn115MoodFreeMin; mood <= cn115MoodMax; mood++ {
		seen[mood] = true
	}
	out := make([]uint16, 0, len(seen))
	for mood := range seen {
		out = append(out, mood)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// sendMoodPage5 推 CN1545 第 5 页(账号已解锁心情列表)。
func sendMoodPage5(env compatOpEnv) error {
	if env.send == nil {
		return nil
	}
	return env.send(0, 1545, gamewire.MoodOwnedPageBody(moodUnlockedMoods(env)))
}

// sendTitleAchievementSync 推 N345 称号成就登录同步:称号簿奖励心情的称号任务
// 全部以 remaining=0 上报(对所有角色一致,等价于 C# CompleteForAllCharacters)。
func sendTitleAchievementSync(env compatOpEnv) error {
	if env.send == nil || titleEmotionRewards == nil {
		return nil
	}
	quests := titleEmotionRewards.QuestIDs()
	if len(quests) == 0 {
		return nil
	}
	entries := make([]gamewire.TitleAchievementSyncEntry, 0, len(quests))
	for _, q := range quests {
		if q < 1 || q > 65534 {
			continue
		}
		entries = append(entries, gamewire.TitleAchievementSyncEntry{QuestID: uint32(q)})
	}
	if len(entries) == 0 {
		return nil
	}
	return env.send(0, 345, gamewire.TitleAchievementSyncBody(entries))
}

// sendMoodAndTitleSync 城镇初始化完成后:先同步称号成就(345),再补发第 5 页心情(1545)。
func sendMoodAndTitleSync(env compatOpEnv) error {
	if err := sendTitleAchievementSync(env); err != nil {
		return err
	}
	return sendMoodPage5(env)
}
