package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand/v2"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/world"
)

// etc/dungeonetc/antievilinfo.etc, [specific info] 100003306..311.
// All six [enter limit anti evil] maps share the same normal..slayer row.
var seonNormalFame = [...]uint32{14331, 14860, 15632, 17854, 20528}

// World maps 352..354 each have two regular dungeons behind a story quest.
var seonGateQuests = [...]uint16{21194, 21221, 21237}

func isSeonNormal(id uint32) bool {
	return id >= 100003306 && id <= 100003311
}

func seonUnlockedGates(qs []characters.QuestState) byte {
	var mask byte
	for _, q := range qs {
		if q.Status != "completed" || q.Remaining != 0 {
			continue
		}
		for i, id := range seonGateQuests {
			if q.ID == id {
				mask |= 1 << i
			}
		}
	}
	return mask
}

// CN N5 reads u16 count, then (u32 dungeon, i8 highest unlocked tier).
// It updates individual permissions. This is not an availability bitmask.
// All five step-up conditions are empty. Fame is checked on each entry.
func seonPermissions(gates byte) []byte {
	b := make([]byte, 2, 32)
	for i := range seonGateQuests {
		if gates&(1<<i) == 0 {
			continue
		}
		for j := range 2 {
			b = binary.LittleEndian.AppendUint32(b, uint32(100003306+2*i+j))
			b = append(b, byte(len(seonNormalFame)-1))
		}
	}
	binary.LittleEndian.PutUint16(b, uint16((len(b)-2)/5))
	return b
}

func selectSeonNormal(store *characters.Store, role int64, ds catalog.Dungeons, request []byte, town *world.Session, level byte, qs []characters.QuestState) (catalog.Dungeon, error) {
	if len(request) != 32 || town == nil || town.Transient || !isSeonNormal(binary.LittleEndian.Uint32(request)) {
		return catalog.Dungeon{}, entryDenied("请从晴烟对应的地下城入口进入。")
	}
	gate := (binary.LittleEndian.Uint32(request) - 100003306) / 2
	if seonUnlockedGates(qs)&(1<<gate) == 0 {
		return catalog.Dungeon{}, entryDenied("请先完成该区域的主线任务。")
	}
	items, err := store.Items(context.Background(), role)
	if err != nil {
		return catalog.Dungeon{}, err
	}
	fame, _ := roleFame567(store, role, items, level)
	return chooseSeonNormal(ds, request, level, town.Position.Town, town.Position.Area, fame)
}

func chooseSeonNormal(dungeons catalog.Dungeons, request []byte, level byte, town, area uint32, fame uint32) (catalog.Dungeon, error) {
	var empty catalog.Dungeon
	if len(request) != 32 || binary.LittleEndian.Uint32(request[16:]) != 0 {
		return empty, fmt.Errorf("invalid ordinary Seon selection")
	}
	id, tier := binary.LittleEndian.Uint32(request), request[4]
	if !isSeonNormal(id) || int(tier) >= len(seonNormalFame) {
		return empty, fmt.Errorf("invalid ordinary Seon dungeon %d or difficulty %d", id, tier)
	}
	// World maps 352, 353 and 354 each serve two ordinary dungeons.
	if town != 168 || area != 5+(id-100003306)/2 {
		return empty, entryDenied("请从晴烟对应的地下城入口进入。")
	}
	// Each map has three unweighted routes. C16[4] selects a difficulty
	// for any of them. Never use it as an index into the maze list.
	var routes []catalog.Dungeon
	for _, d := range dungeons.Dungeons {
		if d.ID != id || d.QuestID != 0 {
			continue
		}
		flags := catalog.SectionTokens(d.Source, "[difficulty level]")
		if !d.SeonNormal() || len(d.Rooms) == 0 || int(tier) >= len(flags) || flags[tier].Type != 0 || flags[tier].Value != 1 {
			return empty, entryDenied("当前无法进入该地下城难度。")
		}
		if uint32(level) < d.MinimumLevel {
			return empty, entryDenied(fmt.Sprintf("等级不足，入场需要 %d 级。", d.MinimumLevel))
		}
		d.Difficulty = tier
		d.MinimumFame = max(d.MinimumFame, seonNormalFame[tier])
		if fame < d.MinimumFame {
			return empty, entryDenied(fmt.Sprintf("冒险家名望不足，入场需要 %d，当前为 %d。", d.MinimumFame, fame))
		}
		routes = append(routes, d)
	}
	if len(routes) == 0 {
		return empty, entryDenied("未找到该地下城的普通地图。")
	}
	return routes[rand.IntN(len(routes))], nil
}
