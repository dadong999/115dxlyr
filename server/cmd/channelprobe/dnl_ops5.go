package main

import (
	"context"

	"fmt"
)

// 家园(DNL)第五批操作码:1922 建造/扩建/移动/装饰/主题。
// 对照 C# 参考实现(家园完整修复交付包 v1.5.0)Cn115DnlBuildActionHandler +
// DungeonLifeStateCn115 的建筑/装饰/主题存档逻辑。

// dnlThemeValue 取请求里的 u32 槽位:65535 表示"不改"。
func dnlThemeValue(v uint32, old int) int {
	if v == 65535 {
		return old
	}
	return int(v)
}

// dnlIsPrebuildCottage 判断是否为三栋官方预置小屋(type 6/7/8 固定坐标)。
// 这类请求在切图完成前自动发出,C# 回 status=1 但把回显里的 op 改成 0,
// 让客户端不提前本地 SpawnOne、不弹建造窗口,等 OwnTown 统一建出。
func dnlIsPrebuildCottage(op uint32, cat byte, parts []uint32) bool {
	if op != 1 || cat != 2 {
		return false
	}
	t, x, y := parts[3], parts[4], parts[5]
	return (t == 6 && x == 10 && y == 0) || (t == 7 && x == 17 && y == 0) || (t == 8 && x == 20 && y == 0)
}

// dnlDeductOneItem 扣 1 个指定道具:先普通背包(space=0,按槽位升序),再家园材料袋。
// 返回是否从材料袋扣的(用于决定要不要重推 CN2086)。
func dnlDeductOneItem(env compatOpEnv, itemID uint32) (fromBag bool, ok bool) {
	ctx := context.Background()
	items, err := env.store.Items(ctx, env.role.ID)
	if err == nil {
		for _, it := range items {
			if it.Space != 0 || it.Template != itemID || it.Quantity == 0 {
				continue
			}
			if _, err = env.store.ConsumeStackableCount(ctx, env.role.ID, it.Slot, it.Template, 1); err == nil {
				return false, true
			}
		}
	}
	if removed, err := env.store.DnlMaterialBagRemove(ctx, itemID, 1); err == nil && removed > 0 {
		return true, true
	}
	return false, false
}

// dnlTryUpgradeBuilding 对照 C# TryUpgradeBuildingAsync:校验印章与材料(材料袋+背包),
// 扣材料与印章后把建筑/泉水升一级。
func dnlTryUpgradeBuilding(env compatOpEnv, buildType, gx, gy, gx2, gy2 uint32) (bool, string) {
	ctx := context.Background()
	if env.role.ID <= 0 {
		return false, "invalid character"
	}
	actualType := buildType
	realX, realY := gx, gy
	var curLv uint32
	if buildType == 5 {
		lv, err := env.store.DnlTownLevel(ctx, env.role.ID)
		if err != nil {
			return false, "town level unavailable"
		}
		curLv = lv
	} else {
		typ, x, y, lv, ok := env.store.DnlFindBuildingForUpgrade(ctx, env.role.ID, gx, gy, gx2, gy2, buildType)
		if !ok {
			return false, fmt.Sprintf("not a recorded user building at (%d,%d)/(%d,%d) type=%d", gx, gy, gx2, gy2, buildType)
		}
		actualType, realX, realY, curLv = typ, x, y, lv
	}
	cosType := dnlBuildCosType[actualType]
	rows, ok := dnlUpgradeCosts[cosType]
	if !ok || cosType == "" {
		return false, fmt.Sprintf("type %d (%s) has no upgrade cost table", actualType, cosType)
	}
	nextLv := curLv + 1
	cost, ok := rows[nextLv]
	if !ok {
		return false, fmt.Sprintf("max level or missing row for %s curLv=%d", cosType, curLv)
	}
	seal, err := env.store.DnlSealBalance(ctx, env.role.ID)
	if err != nil {
		return false, "seal unavailable"
	}
	if seal < cost.Seal {
		return false, fmt.Sprintf("seal not enough have=%d need=%d", seal, cost.Seal)
	}
	bag, err := env.store.DnlMaterialBag(ctx)
	if err != nil {
		return false, "material bag unavailable"
	}
	items, err := env.store.Items(ctx, env.role.ID)
	if err != nil {
		return false, "inventory unavailable"
	}
	// 校验材料:材料袋 + 普通背包合并数量。
	for _, mat := range cost.Mats {
		have := uint64(bag[mat.Item])
		for _, it := range items {
			if it.Template == mat.Item && it.Quantity > 0 {
				have += uint64(it.Quantity)
			}
		}
		if have < uint64(mat.Cnt) {
			return false, fmt.Sprintf("mat %d not enough have=%d need=%d", mat.Item, have, mat.Cnt)
		}
	}
	// 扣材料(先材料袋,不足再背包)。
	for _, mat := range cost.Mats {
		if mat.Cnt == 0 {
			continue
		}
		removed, _ := env.store.DnlMaterialBagRemove(ctx, mat.Item, mat.Cnt)
		left := mat.Cnt - removed
		if left > 0 {
			for _, it := range items {
				if left == 0 {
					break
				}
				if it.Space != 0 || it.Template != mat.Item || it.Quantity == 0 {
					continue
				}
				use := it.Quantity
				if use > left {
					use = left
				}
				if _, err = env.store.ConsumeStackableCount(ctx, env.role.ID, it.Slot, it.Template, use); err != nil {
					return false, fmt.Sprintf("deduct failed for %d slot=%d", mat.Item, it.Slot)
				}
				left -= use
			}
			if left > 0 {
				return false, fmt.Sprintf("deduct shortfall for %d left=%d", mat.Item, left)
			}
		}
	}
	if err = env.store.DnlSetSealBalance(ctx, env.role.ID, seal-cost.Seal); err != nil {
		return false, "seal write failed"
	}
	if buildType == 5 {
		if err = env.store.DnlSetTownLevel(ctx, env.role.ID, nextLv); err != nil {
			return false, "town level save failed"
		}
		if lv, _ := env.store.DnlTownLevel(ctx, env.role.ID); lv != nextLv {
			return false, fmt.Sprintf("failed to save new level %d", nextLv)
		}
	} else {
		saved, serr := env.store.DnlSaveBuildingLevel(ctx, env.role.ID, actualType, realX, realY, nextLv)
		if serr != nil || !saved {
			return false, fmt.Sprintf("failed to save new level %d", nextLv)
		}
	}
	return true, fmt.Sprintf("upgraded %s(type=%d) at (%d,%d) %d->%d -seal=%d", cosType, actualType, realX, realY, curLv, nextLv, cost.Seal)
}
