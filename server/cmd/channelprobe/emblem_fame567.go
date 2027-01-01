package main

import (
	"context"
	"sort"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

// 星徽徽章名望。对照 C# Cn110EquipmentWave2.EmblemFame / StarEmblemItemFame
// (DNF115星徽徽章名望修复分享包-20270101):
// 徽章脚本只有 [grade](品级)、没有 [fame value],原逻辑走通用名望恒为 0,
// 改按品级取值并把整个星徽盘计入角色名望。

// emblemGrade 读取脚本里的 [grade] 值(PVF 中为 [grade] 后紧跟一个整数)。
func emblemGrade(script catalog.Script) uint32 {
	for i, cell := range script.Cells {
		if cell.Type != 3 || cell.Text != "[grade]" || i+1 >= len(script.Cells) {
			continue
		}
		next := script.Cells[i+1]
		if next.Type == 0 && next.Value >= 0 {
			return uint32(next.Value)
		}
	}
	return 0
}

// starEmblemItemFame 按品级给单枚徽章名望:
// 1(普通/暗淡) 20、2(华丽) 35、3(灿烂) 50、4(白金) 232、7(玲珑) 65、8(神圣) 80;
// 其它品级或取不到 [grade] 时回退到通用基础名望计算。
func starEmblemItemFame(item catalog.Item) uint32 {
	switch emblemGrade(item.Source) {
	case 1:
		return 20
	case 2:
		return 35
	case 3:
		return 50
	case 4:
		return 232
	case 7:
		return 65
	case 8:
		return 80
	}
	if v, err := catalog.BaseFame(item.Source); err == nil {
		return v
	}
	return 0
}

// emblemBoardFame 计算整个星徽盘的名望:普通槽(0..4)每枚全额累加;
// 白金槽(5..6)只取最高的 2 枚(对照 C# EmblemFame 的 platinum.Take(2))。
func emblemBoardFame(board characters.EmblemBoard567, lookup func(uint32) (catalog.Item, bool)) uint32 {
	if lookup == nil {
		return 0
	}
	var ordinary uint64
	var platinum []uint32
	for group := 0; group < 7; group++ {
		slots := characters.EmblemSlots567(group)
		for slot := 0; slot < slots; slot++ {
			id := board[group][slot]
			if id == 0 {
				continue
			}
			item, ok := lookup(id)
			if !ok {
				continue
			}
			value := starEmblemItemFame(item)
			if group >= 5 {
				platinum = append(platinum, value)
			} else {
				ordinary += uint64(value)
			}
		}
	}
	sort.Slice(platinum, func(i, j int) bool { return platinum[i] > platinum[j] })
	for i := 0; i < len(platinum) && i < 2; i++ {
		ordinary += uint64(platinum[i])
	}
	if ordinary > uint64(^uint32(0)) {
		ordinary = uint64(^uint32(0))
	}
	return uint32(ordinary)
}

// emblemFame567 读取角色星徽盘并计算徽章名望;读盘失败按 0 处理(不影响基础名望)。
func emblemFame567(store *characters.Store, role int64, lookup func(uint32) (catalog.Item, bool)) uint32 {
	if store == nil || role <= 0 || lookup == nil {
		return 0
	}
	board, err := store.Emblems567(context.Background(), role)
	if err != nil {
		return 0
	}
	return emblemBoardFame(board, lookup)
}

// roleFame567 在穿戴装备名望(含誓约套装)之上叠加星徽徽章名望,
// 作为角色名望的统一入口(替代原先只算装备/誓约的 wornFame567 调用)。
func roleFame567(store *characters.Store, role int64, items []characters.Item, level byte) (uint32, []uint32) {
	base, missing := wornFame567(items, level)
	extra := emblemFame567(store, role, itemByTemplate)
	extra += symbolEmblemFame567(store, role)
	if extra == 0 {
		return base, missing
	}
	if uint64(base)+uint64(extra) > uint64(^uint32(0)) {
		return ^uint32(0), missing
	}
	return base + extra, missing
}

// symbolEmblemFame567 mirrors Cn115Inventory.Fame's symbol resonance sum.
func symbolEmblemFame567(store *characters.Store, role int64) uint32 {
	if store == nil || role <= 0 || resonanceCat567 == nil {
		return 0
	}
	state, err := store.SymbolResonance567(context.Background(), role)
	if err != nil || !state.Exists || len(state.Symbols) != 15 {
		return 0
	}
	fame, err := resonanceCat567.TotalFame(state.Symbols)
	if err != nil {
		return 0
	}
	return fame
}
