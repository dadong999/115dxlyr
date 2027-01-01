package main

import (
	"context"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// 成就系统(CN115 版)协议层辅助。对照 C# Cn115Achievements:
//   - 登录/城镇初始化后推一次 N2168 成就快照(C# LoginAsync);
//   - C1983 查询/领取分类、C1984 设置铭牌并回显。
// 真正的目录与存档在 internal/catalog/achievement115.go 与
// internal/characters/achievement_cn.go。

// achievementNoticeBody 把存档快照转成 N2168 的包体。
func achievementNoticeBody(snap *characters.AchievementSnapshotCN) []byte {
	if snap == nil {
		return nil
	}
	cats := make([]gamewire.AchievementCategoryRowCN, len(snap.Categories))
	for i, row := range snap.Categories {
		cats[i] = gamewire.AchievementCategoryRowCN{ID: int32(row.ID), X: int32(row.X), Y: int32(row.Y)}
	}
	entries := make([]gamewire.AchievementEntryRowCN, len(snap.Entries))
	for i, row := range snap.Entries {
		entries[i] = gamewire.AchievementEntryRowCN{ID: int32(row.ID), Stage: int32(row.Stage), Progress: int32(row.Progress), D: int32(row.D), E: int32(row.E)}
	}
	rep := uint16(0)
	if snap.Reputation > 0 {
		rep = uint16(snap.Reputation)
	}
	return gamewire.AchievementNoticeCN(cats, entries, int32(snap.Total), rep, snap.Percent)
}

// achievementSnapshot 调用存档层生成快照;nil 表示 C# 同样返回 null 的请求。
func achievementSnapshot(env compatOpEnv, kind, id int, reputation *int) (*characters.AchievementSnapshotCN, error) {
	if env.store == nil || env.role == nil {
		return nil, nil
	}
	return env.store.AchievementSnapshotCN(context.Background(), env.account(), env.role.ID, kind, id, reputation)
}

// sendAchievementSnapshot 推 N2168。返回 false 表示快照为空(C# 静默分支)。
func sendAchievementSnapshot(env compatOpEnv, kind, id int, reputation *int) (bool, error) {
	snap, err := achievementSnapshot(env, kind, id, reputation)
	if err != nil || snap == nil {
		return false, err
	}
	body := achievementNoticeBody(snap)
	if body == nil {
		return false, nil
	}
	return true, env.send(0, 2168, body)
}

// sendAchievementLoginSync 对应 C# Cn115Achievements.LoginAsync:选角/城镇初始化后推一次
// 完整快照(kind=0)。失败只写事件,不打断登录。
func sendAchievementLoginSync(env compatOpEnv) error {
	sent, err := sendAchievementSnapshot(env, 0, 0, nil)
	if err != nil {
		env.log("achievement_login_sync_error", map[string]any{"error": err.Error()})
		return nil
	}
	if sent {
		env.log("achievement_login_sync_sent", map[string]any{"role": env.roleID()})
	}
	return nil
}

// refreshAchievementAppearance 对应 C# 1984 成功后补发的 inventory.BuildAppearance:
// 客户端用 N2 重画角色(铭牌变化)。只在城镇/非副本场景发。
func refreshAchievementAppearance(env compatOpEnv) error {
	if env.store == nil || env.role == nil || !env.town() {
		return nil
	}
	items, err := env.store.Items(context.Background(), env.role.ID)
	if err != nil {
		return nil
	}
	basic, err := gamewire.UserInfoBasic565WithEquipment(uint16(env.role.ID), env.role.Name, env.role.Profession, env.role.PackedGrowth(), env.role.Level, items)
	if err != nil || len(basic) == 0 {
		return nil
	}
	return env.send(0, 2, basic)
}
