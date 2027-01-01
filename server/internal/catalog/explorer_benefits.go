package catalog

import (
	"fmt"
	"math"
	"strings"

	"dnflocal/internal/pvf"
)

// ExplorerLevelBenefit 是冒险团某一等级提供的账号级加成。
//
// 对照 C# ExplorerLevelBenefit:
//   - Stats 为四维加成,键固定为 str/con/int/wis;
//   - ClearExperiencePercent 为通关经验加成百分比([grow] clear result exp up)。
type ExplorerLevelBenefit struct {
	Stats                  map[string]int32
	ClearExperiencePercent float64
}

// Stat 返回四维加成值,未声明的维度返回 0。
func (b ExplorerLevelBenefit) Stat(name string) int32 {
	if b.Stats == nil {
		return 0
	}
	return b.Stats[strings.ToLower(strings.TrimSpace(name))]
}

// parseExplorerBenefits 解析 [attribute list] 里的全部 [attribute] 块,
// 严格对照 C# PvfExplorerBenefits 的校验顺序与失败条件:
//
//	[attribute] 后的第一个 token 必须是正整数等级;
//	块内每个 [stat] 必须是 (等级, str|con|int|wis, 非负整数);
//	[grow] 最多出现一次,且必须是 (等级, "clear result exp up", 非负数);
//	等级必须落在 1..bits 之间;四个维度必须齐全且互不重复;
//	1..maximum 每一级都必须存在。
//
// 任何一条不满足都整体报错,与 C# 抛 InvalidDataException 后拒绝加载目录一致。
func parseExplorerBenefits(cells []pvf.Token, maximum int) (map[int]ExplorerLevelBenefit, error) {
	levels := map[int]ExplorerLevelBenefit{}
	for i := 0; i < len(cells); i++ {
		label, closing, ok := textLabel(cells[i])
		if !ok || closing || label != "attribute" {
			continue
		}
		j := i + 1
		for ; j < len(cells); j++ {
			l2, c2, ok2 := textLabel(cells[j])
			if ok2 && c2 && l2 == "attribute" {
				break
			}
		}
		if j == len(cells) || i+1 == j {
			return nil, fmt.Errorf("explorer: unclosed/invalid [attribute]")
		}
		levelBits, ok := explorerBits(cells[i+1])
		if !ok || levelBits < 1 {
			return nil, fmt.Errorf("explorer: unclosed/invalid [attribute]")
		}
		stats := map[string]int32{}
		var clearPercent float64
		growSeen := false
		// 块内段从 i+2 开始,到 j 之前结束(与 C# Skip(i+2).Take(j-i-2) 一致)。
		for _, section := range textSections(cells[i+2 : j]) {
			if section.name != "stat" && section.name != "grow" {
				continue
			}
			values := section.values
			if len(values) < 3 {
				return nil, fmt.Errorf("explorer: invalid benefit level")
			}
			rowLevel, ok := explorerBits(values[0])
			if !ok || rowLevel < 1 || rowLevel > levelBits {
				return nil, fmt.Errorf("explorer: invalid benefit level")
			}
			if section.name == "stat" {
				name := strings.ToLower(strings.TrimSpace(values[1].Text))
				switch name {
				case "str", "con", "int", "wis":
				default:
					return nil, fmt.Errorf("explorer: invalid stat benefit")
				}
				amount, ok := explorerBits(values[2])
				if !ok || amount < 0 {
					return nil, fmt.Errorf("explorer: invalid stat benefit")
				}
				if _, dup := stats[name]; dup {
					return nil, fmt.Errorf("explorer: invalid stat benefit")
				}
				stats[name] = amount
				continue
			}
			if growSeen || strings.TrimSpace(values[1].Text) != "clear result exp up" {
				return nil, fmt.Errorf("explorer: unknown growth benefit")
			}
			percent, err := explorerAmount(values[2])
			if err != nil {
				return nil, fmt.Errorf("explorer: unknown growth benefit")
			}
			clearPercent = percent
			growSeen = true
		}
		if len(stats) != 4 {
			return nil, fmt.Errorf("explorer: incomplete/duplicate benefits")
		}
		level := int(levelBits)
		if _, dup := levels[level]; dup {
			return nil, fmt.Errorf("explorer: incomplete/duplicate benefits")
		}
		levels[level] = ExplorerLevelBenefit{Stats: stats, ClearExperiencePercent: clearPercent}
		i = j
	}
	if maximum < 1 {
		return nil, fmt.Errorf("explorer: incomplete benefit table")
	}
	for l := 1; l <= maximum; l++ {
		if _, ok := levels[l]; !ok {
			return nil, fmt.Errorf("explorer: incomplete benefit table")
		}
	}
	return levels, nil
}

// explorerBits 读取 PVF 整型 token 的有符号值。C# 的 IsInteger 判定对应
// Go 的 Type==0;非整数 token 返回 ok=false。
func explorerBits(t pvf.Token) (int32, bool) {
	if t.Type != 0 {
		return 0, false
	}
	return t.Value, true
}

// explorerAmount 对照 C# PvfDungeonExperience.Number:整数取 Bits,
// 否则必须是有限非负的单精度浮点。负整数同样被拒绝。
func explorerAmount(t pvf.Token) (float64, error) {
	if t.Type == 0 {
		if t.Value < 0 {
			return 0, fmt.Errorf("expected nonnegative PVF amount")
		}
		return float64(t.Value), nil
	}
	if t.Type != 2 {
		return 0, fmt.Errorf("expected nonnegative PVF amount")
	}
	v := float64(t.Number)
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, fmt.Errorf("expected nonnegative PVF amount")
	}
	return v, nil
}

// Benefit 返回指定冒险团等级的加成。缺失等级返回零值,false。
func (c *ExplorerCatalog) Benefit(level int) (ExplorerLevelBenefit, bool) {
	if c == nil || c.Benefits == nil {
		return ExplorerLevelBenefit{}, false
	}
	b, ok := c.Benefits[level]
	return b, ok
}

// ClearExperiencePercent 返回指定冒险团等级的通关经验加成百分比。
// 等级超出表范围时返回 0,与 C# 结算在越界时抛异常前被上层拦截的语义一致:
// 调用方必须先确认等级落在 1..MaxLevel。
func (c *ExplorerCatalog) ClearExperiencePercent(level int) float64 {
	b, ok := c.Benefit(level)
	if !ok {
		return 0
	}
	return b.ClearExperiencePercent
}
