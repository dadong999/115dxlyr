package catalog

import (
	"dnflocal/internal/pvf"
	"fmt"
	"math"
)

func (g Gameplay) ClearDisabled(d Dungeon) bool {
	for _, t := range d.Source.Cells {
		if t.Text == "[disable clear reward]" {
			return true
		}
	}
	return false
}
func rewardNumber(t pvf.Token) (float64, error) {
	v := float64(t.Value)
	if t.Type == 2 {
		v = float64(t.Number)
	} else if t.Type != 0 {
		return 0, fmt.Errorf("non-numeric reward rule")
	}
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, fmt.Errorf("invalid reward rate")
	}
	return v, nil
}

// ClearExperience follows 90CN's base-table, weight and difficulty formula.
// Rates and level data come exclusively from the retained current PVF.
// Score/card rewards are separate from this base experience component.
func (g Gameplay) ClearExperience(d Dungeon) (uint32, error) {
	base, _, e := g.ClearExperienceParts(d, 0)
	return base, e
}

// ClearExperienceParts 对照 C# PvfDungeonExperience.Calculate,返回
// (Base, Bonus):Base 为 基础表 × 权重 × 难度倍率 × [clear exp bonusrate];
// Bonus 为 Base × explorerPercent / 100,即冒险团等级福利里
// [grow] clear result exp up 给出的通关经验加成。
//
// C# 在 Cn115DungeonSettlement.Calculate 里把 Bonus 作为独立分量参与后续
// 加成叠加,因此这里必须分开返回而不是提前合并。
func (g Gameplay) ClearExperienceParts(d Dungeon, explorerPercent float64) (uint32, uint32, error) {
	if g.ClearDisabled(d) {
		return 0, 0, nil
	}
	if explorerPercent < 0 || math.IsNaN(explorerPercent) || math.IsInf(explorerPercent, 0) {
		return 0, 0, fmt.Errorf("invalid explorer clear experience percent")
	}
	base := section(g.Rules["n_quest/questparameter.etc"].Cells, "[exp reward table]")
	at := (int(d.Basis) - 1) * 2
	if d.Basis < 1 || at+1 >= len(base) || base[at+1].Type != 0 || base[at+1].Value != -1 {
		return 0, 0, fmt.Errorf("clear experience basis missing")
	}
	exp, e := rewardNumber(base[at])
	if e != nil {
		return 0, 0, e
	}
	rates := section(g.Rules["etc/(r)serverparameter.etc"].Cells, "[dungeon difficulty exp bonusrate]")
	if int(d.Difficulty) >= len(rates) {
		return 0, 0, fmt.Errorf("source clear difficulty rate missing")
	}
	rate, e := rewardNumber(rates[d.Difficulty])
	if e != nil {
		return 0, 0, e
	}
	// C# 构造 PvfDungeonExperience 时要求 [clear exp bonusrate] 恰好一个值,
	// 并要求难度倍率恰好 5 项;任一不满足都拒绝加载经验表。
	clearRates := section(g.Rules["etc/(r)serverparameter.etc"].Cells, "[clear exp bonusrate]")
	if len(clearRates) != 1 || len(rates) != 5 {
		return 0, 0, fmt.Errorf("invalid clear experience rates")
	}
	clearRate, e := rewardNumber(clearRates[0])
	if e != nil {
		return 0, 0, e
	}
	weight := 1.0 //90CN neutral weight when the optional dungeon field is absent.
	if v := section(d.Source.Cells, "[experience increasing point]"); len(v) > 0 {
		if len(v) != 1 {
			return 0, 0, fmt.Errorf("invalid dungeon experience weight")
		}
		weight, e = rewardNumber(v[0])
		if e != nil {
			return 0, 0, e
		}
	}
	// 保持 exp*rate*weight 的既有求值顺序,再乘 ClearRate,避免在 ClearRate 为
	// 1.0 时因浮点重排改变既有结算结果。
	result := math.Floor(exp * rate * weight * clearRate)
	if result > math.MaxUint32 {
		return 0, 0, fmt.Errorf("clear experience overflow")
	}
	baseValue := uint32(result)
	bonus := math.Floor(float64(baseValue) * explorerPercent / 100)
	if bonus > math.MaxUint32 {
		return 0, 0, fmt.Errorf("clear experience bonus overflow")
	}
	return baseValue, uint32(bonus), nil
}
