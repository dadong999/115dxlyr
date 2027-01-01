package tutorial

import (
	"context"
	"fmt"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

// explorerClearPercent 是进程级的冒险团通关经验加成解析器,由 channelprobe 在
// 目录加载完成后注入一次。会话构造点分散在多个文件与多条登录/进图路径上,
// 逐点注入容易遗漏,因此这里用包级解析器统一提供。
//
// 未注入时返回 0,即不叠加冒险团加成(与 C# 在 explorer 目录缺失时无法结算
// 加成的降级行为一致)。解析器本身必须是并发安全的:多个副本会话可能同时结算。
var explorerClearPercent func(store *characters.Store, role int64) (float64, error)

// SetExplorerClearPercent 注入冒险团等级福利的通关经验加成解析器。
// 传入 nil 表示取消注入。
func SetExplorerClearPercent(resolver func(store *characters.Store, role int64) (float64, error)) {
	explorerClearPercent = resolver
}

// NewExplorerClearPercentResolver 构造一个基于冒险团目录的解析器:
//
//	账号累计经验 → catalog.Project 得出冒险团等级 → 该等级的
//	[grow] clear result exp up 百分比。
//
// 对照 C# Cn115DungeonSettlement.Calculate:
//	explorer.Project(accountExperience).Level → explorer.Benefits.Levels[key].ClearExperiencePercent
//
// 等级落在 1..MaxLevel 之外时返回 0 而不是报错,与 C# 结算在越界时由上层
// 拦截的语义保持一致(正常流程里 Project 不会越界)。
func NewExplorerClearPercentResolver(c *catalog.ExplorerCatalog) func(store *characters.Store, role int64) (float64, error) {
	if c == nil {
		return nil
	}
	return func(store *characters.Store, role int64) (float64, error) {
		if store == nil || role <= 0 {
			return 0, nil
		}
		experience, err := store.ExplorerAccountExperience(context.Background())
		if err != nil {
			return 0, err
		}
		level, _ := c.Project(int64(experience))
		if level < 1 || int(level) > c.MaxLevel {
			return 0, nil
		}
		benefit, ok := c.Benefit(int(level))
		if !ok {
			return 0, fmt.Errorf("explorer benefit level %d missing", level)
		}
		return benefit.ClearExperiencePercent, nil
	}
}

// sessionExplorerClearPercent 返回当前会话应叠加的冒险团通关经验加成百分比。
func sessionExplorerClearPercent(store *characters.Store, role int64) (float64, error) {
	if explorerClearPercent == nil {
		return 0, nil
	}
	return explorerClearPercent(store, role)
}
