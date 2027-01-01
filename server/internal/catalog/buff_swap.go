package catalog

import (
	"fmt"
	"strings"

	"dnflocal/internal/pvf"
)

// 56.7.15 增益强化(Buff Swap)目录。对照 C# PvfBuffSwapCatalog:
//
//	skill/switchingsupportskill.etc —— 每个职业分支([character type] + 转职号)可选的
//	  增益技能列表([skill] 里按 (skill,?) 成对给出,取每对的第一个值)
//	etc/buffswitchinglocklist.cos —— [info] 块里的 [target] 与 [lock parts type],
//	  供 Locked 查询(客户端锁定提示与服务端复核共用同一份数据)。
const (
	buffSwapSupportPath = "skill/switchingsupportskill.etc"
	buffSwapLockPath    = "etc/buffswitchinglocklist.cos"
)

type BuffSwapBranch struct {
	Job    string
	Growth byte
	Skills []uint16
}

type BuffSwapTarget struct {
	Job       string
	Growth    int
	Awakening int
	Skill     int
}

type BuffSwapLock struct {
	Targets []BuffSwapTarget
	Types   []string
}

type BuffSwapCatalog struct {
	Source   pvf.ArchiveSnapshot
	Branches []BuffSwapBranch
	Locks    []BuffSwapLock
}

// BuffSwapJobToken 把角色 profession(list/character.lst 行号)换成 PVF 的
// 职业 token(如 "[swordman]"),与 C# Cn115Inventory.JobToken 的来源一致。
func BuffSwapJobToken(profession byte) (string, bool) {
	if int(profession) < len(artifactJobs567) {
		return artifactJobs567[profession], true
	}
	return "", false
}

func ImportBuffSwapCatalog(a *pvf.Archive) (*BuffSwapCatalog, error) {
	if a == nil {
		return nil, fmt.Errorf("buff swap catalog requires a script source")
	}
	cells, err := a.Tokens(buffSwapSupportPath)
	if err != nil {
		return nil, err
	}
	out := &BuffSwapCatalog{Source: a.Snapshot()}
	seenBranch := map[[2]string]bool{}
	for i := 0; i < len(cells); i++ {
		if cells[i].Type != 3 || cells[i].Text != "[character type]" {
			continue
		}
		if i+3 >= len(cells) || cells[i+1].Type != 6 || strings.TrimSpace(cells[i+1].Text) == "" || cells[i+2].Type != 0 {
			return nil, fmt.Errorf("buff swap: invalid character type entry at token %d", i)
		}
		growth := cells[i+2].Value
		if growth < 0 || growth > 255 {
			return nil, fmt.Errorf("buff swap: invalid growth %d at token %d", growth, i)
		}
		job := strings.TrimSpace(cells[i+1].Text)
		if !strings.HasPrefix(job, "[") {
			job = "[" + job + "]"
		}
		if cells[i+3].Type != 3 || cells[i+3].Text != "[skill]" {
			return nil, fmt.Errorf("buff swap: missing buff support skill list at token %d", i)
		}
		end := -1
		for j := i + 4; j < len(cells); j++ {
			if cells[j].Type == 3 && cells[j].Text == "[/skill]" {
				end = j
				break
			}
		}
		if end < 0 || (end-(i+4))%2 != 0 {
			return nil, fmt.Errorf("buff swap: invalid buff support skill pairs at token %d", i)
		}
		branch := BuffSwapBranch{Job: job, Growth: byte(growth)}
		for j := i + 4; j < end; j += 2 {
			if cells[j].Type != 0 || cells[j+1].Type != 0 || cells[j].Value <= 0 || cells[j].Value > 65535 || cells[j+1].Value < 0 {
				return nil, fmt.Errorf("buff swap: invalid buff skill pair at token %d", j)
			}
			branch.Skills = append(branch.Skills, uint16(cells[j].Value))
		}
		if len(branch.Skills) == 0 {
			return nil, fmt.Errorf("buff swap: empty buff branch at token %d", i)
		}
		key := [2]string{job, fmt.Sprint(growth)}
		if seenBranch[key] {
			return nil, fmt.Errorf("buff swap: duplicate branch %s growth %d", job, growth)
		}
		seenBranch[key] = true
		out.Branches = append(out.Branches, branch)
		i = end
	}
	if len(out.Branches) == 0 {
		return nil, fmt.Errorf("buff swap: missing buff branches")
	}

	lockCells, err := a.Tokens(buffSwapLockPath)
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(lockCells); i++ {
		if lockCells[i].Type != 3 || lockCells[i].Text != "[info]" {
			continue
		}
		end := -1
		for j := i + 1; j < len(lockCells); j++ {
			if lockCells[j].Type == 3 && lockCells[j].Text == "[/info]" {
				end = j
				break
			}
		}
		if end < 0 {
			return nil, fmt.Errorf("buff swap: unclosed buff lock at token %d", i)
		}
		block := lockCells[i+1 : end]
		targetTokens := section(block, "[target]")
		if len(targetTokens) == 0 || len(targetTokens)%4 != 0 {
			return nil, fmt.Errorf("buff swap: invalid buff lock targets at token %d", i)
		}
		var lock BuffSwapLock
		for k := 0; k < len(targetTokens); k += 4 {
			if targetTokens[k].Type != 6 || targetTokens[k+1].Type != 0 || targetTokens[k+2].Type != 0 || targetTokens[k+3].Type != 0 {
				return nil, fmt.Errorf("buff swap: invalid buff lock target at token %d", i+k)
			}
			lock.Targets = append(lock.Targets, BuffSwapTarget{
				Job: targetTokens[k].Text, Growth: int(targetTokens[k+1].Value),
				Awakening: int(targetTokens[k+2].Value), Skill: int(targetTokens[k+3].Value),
			})
		}
		for _, t := range section(block, "[lock parts type]") {
			if t.Type != 6 || strings.TrimSpace(t.Text) == "" {
				return nil, fmt.Errorf("buff swap: invalid buff lock parts type at token %d", i)
			}
			lock.Types = append(lock.Types, t.Text)
		}
		out.Locks = append(out.Locks, lock)
		i = end
	}
	if len(out.Locks) == 0 {
		return nil, fmt.Errorf("buff swap: missing buff lock rules")
	}
	return out, nil
}

// Supports 与 C# PvfBuffSwapCatalog.Supports 一致:skill 0 表示清空当前增益技能,
// 只要职业分支存在就允许。
func (c *BuffSwapCatalog) Supports(job string, growth byte, skill uint16) bool {
	if c == nil {
		return false
	}
	if skill == 0 {
		return true
	}
	for _, b := range c.Branches {
		if b.Job != job || b.Growth != growth {
			continue
		}
		for _, s := range b.Skills {
			if s == skill {
				return true
			}
		}
	}
	return false
}

// Locked 复刻 C# PvfBuffSwapCatalog.Locked:某职业技能的指定部位类型是否落在
// 锁定表里。skill 0 时对锁定表里的该职业分支技能也视为命中。
func (c *BuffSwapCatalog) Locked(job string, growth, awakening int, skill uint16, kind string) bool {
	if c == nil {
		return false
	}
	for _, l := range c.Locks {
		typeHit := false
		for _, t := range l.Types {
			if t == kind {
				typeHit = true
				break
			}
		}
		if !typeHit {
			continue
		}
		for _, t := range l.Targets {
			if t.Job != "[all]" && t.Job != job {
				continue
			}
			if t.Growth != -1 && t.Growth != growth {
				continue
			}
			if t.Awakening != -1 && t.Awakening != awakening {
				continue
			}
			if t.Skill == 0 || t.Skill == int(skill) || (skill == 0 && growth >= 0 && growth <= 255 && c.Supports(job, byte(growth), uint16(t.Skill))) {
				return true
			}
		}
	}
	return false
}
