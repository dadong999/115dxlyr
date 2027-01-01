package main

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/world"
)

func orderDungeonID(id uint32) bool {
	return id == 100005014 || id == 100005067 || id == 100005068
}

func entryDenied(message string) error { return &characters.DungeonEntryDenied{Message: message} }

func entryNotice(actor uint16, err error) []byte {
	message := "入场数据校验失败，请重新选择副本。"
	var denied *characters.DungeonEntryDenied
	if errors.As(err, &denied) {
		message = denied.Message
	}
	b, e := gamewire.SystemNotice(actor, message)
	if e != nil {
		b, _ = gamewire.SystemNotice(actor, "入场失败，请检查材料、名望和疲劳值。")
	}
	return b
}

// Only the order gate has a source-backed, weighted solo selection. Never
// relax accepted-quest or unique-maze checks on the story route.
func chooseOrderMaze(ds catalog.Dungeons, request []byte, town *world.Session, level byte, fame, roll uint32) (catalog.Dungeon, error) {
	var chosen catalog.Dungeon
	if len(request) != 32 || !orderDungeonID(binary.LittleEndian.Uint32(request)) || binary.LittleEndian.Uint32(request[16:]) != 0 || roll >= 1000000 {
		return chosen, fmt.Errorf("invalid order dungeon selection")
	}
	if town == nil || town.Transient || town.Position.Town != 241 || town.Position.Area != 1 {
		return chosen, entryDenied("请从对应的地下城入口进入。")
	}
	id := binary.LittleEndian.Uint32(request)
	var total uint64
	for _, d := range ds.Dungeons {
		if d.ID != id {
			continue
		}
		if d.QuestID != 0 || d.MazeWeight == 0 || d.EntryFatigue == 0 || d.MinimumFatigue != 1 || d.NoFatigue || !d.FatigueStartOnly || len(d.EntryCosts) == 0 || d.MinimumFame == 0 {
			return catalog.Dungeon{}, fmt.Errorf("incomplete order dungeon rules")
		}
		if uint32(level) < d.MinimumLevel {
			return catalog.Dungeon{}, entryDenied(fmt.Sprintf("等级不足，入场需要 %d 级。", d.MinimumLevel))
		}
		if fame < d.MinimumFame {
			return catalog.Dungeon{}, entryDenied(fmt.Sprintf("冒险家名望不足，入场需要 %d，当前为 %d。", d.MinimumFame, fame))
		}
		total += uint64(d.MazeWeight)
		if chosen.ID == 0 && uint64(roll) < total {
			chosen = d
		}
	}
	if total != 1000000 || chosen.ID == 0 {
		return catalog.Dungeon{}, entryDenied("当前缺少该地下城的完整地图数据，暂时无法入场。")
	}
	return chosen, nil
}

func selectOrderDungeon(store *characters.Store, role int64, ds catalog.Dungeons, request []byte, town *world.Session, level byte) (catalog.Dungeon, error) {
	items, err := store.Items(context.Background(), role)
	if err != nil {
		return catalog.Dungeon{}, err
	}
	fame, _ := roleFame567(store, role, items, level)
	return chooseOrderMaze(ds, request, town, level, fame, rand.Uint32N(1000000))
}

func orderEntryCosts(d catalog.Dungeon, names *sql.DB) []characters.DungeonEntryCost {
	costs := make([]characters.DungeonEntryCost, 0, len(d.EntryCosts))
	for _, group := range d.EntryCosts {
		cost := characters.DungeonEntryCost{Amount: group.Count}
		if permanentItems {
			cost.RetainedPasses = group.RetainedPasses
		}
		for _, id := range group.Items {
			if id != group.Item && permanentItems {
				cost.Alternatives = append(cost.Alternatives, characters.DungeonEntryMaterial{Template: id})
			}
		}
		main := characters.DungeonEntryMaterial{Template: group.Item}
		if names != nil {
			_ = names.QueryRow("SELECT name FROM items WHERE id=?", group.Item).Scan(&main.Name)
		}
		cost.Alternatives = append(cost.Alternatives, main)
		costs = append(costs, cost)
	}
	return costs
}
