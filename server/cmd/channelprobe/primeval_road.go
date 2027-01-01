package main

import (
	"context"
	"encoding/binary"
	"fmt"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
	"dnflocal/internal/world"
)

func loadRoadBattle(a *pvf.Archive, gameplay *catalog.Gameplay) (*catalog.PrimevalRoad, error) {
	d, err := catalog.ImportPrimevalRoadDungeon(a)
	if err != nil {
		return nil, err
	}
	loot, err := catalog.ImportPrimevalRoadLoot(a)
	if err != nil {
		return nil, err
	}
	for id, it := range loot.Items {
		if prior, ok := gameplay.Items[id]; ok && (prior.Kind != it.Kind || prior.Stackable != it.Stackable) {
			return nil, fmt.Errorf("event conflicts with existing item %d", id)
		}
	}
	for id, it := range loot.Items {
		if _, ok := gameplay.Items[id]; !ok {
			gameplay.Items[id] = it
		}
		if it.Stackable && id >= 490044000 {
			gameplay.TimedItems = append(gameplay.TimedItems, id)
		}
	}
	if gameplay.Monsters == nil {
		gameplay.Monsters = make(map[uint32]catalog.MonsterDefinition)
	}
	for id, monster := range d.Monsters {
		gameplay.Monsters[id] = monster
	}
	return &catalog.PrimevalRoad{Dungeon: d, Loot: loot}, nil
}

func selectRoadDungeon(road *catalog.PrimevalRoad, store *characters.Store, role int64, town *world.Session, req []byte, qs []characters.QuestState) (catalog.Dungeon, bool, error) {
	var zero catalog.Dungeon
	if road == nil || road.Loot == nil || town == nil || town.Role.ID != role || town.Position.Town != 269 || town.Position.Area != 1 ||
		len(req) != 32 || binary.LittleEndian.Uint32(req) != catalog.PrimevalRoadDungeonID || binary.LittleEndian.Uint32(req[16:]) != 0 {
		return zero, false, entryDenied("请从调律之摇篮的原版入口进入太初之路。")
	}
	unlocked, material := false, false
	for _, q := range qs {
		if q.ID == 26598 && q.Status == "completed" {
			unlocked = true
		}
		if q.ID == 26589 && q.Status == "accepted" {
			material = true
		}
	}
	if !unlocked {
		return zero, false, entryDenied("请先完成赛丽亚的活动任务「神秘旅客的托付之物」。")
	}
	items, err := store.Items(context.Background(), role)
	if err != nil {
		return zero, false, err
	}
	for _, it := range items {
		if it.Template == catalog.RoadQuestItem && it.Quantity > 0 {
			material = false
		}
	}
	fame, _ := roleFame567(store, role, items, town.Role.Level)
	origin, err := road.Loot.Origin(nil)
	if err != nil {
		return zero, false, err
	}
	d, err := road.Dungeon.RollMaze(nil, origin)
	if err != nil {
		return zero, false, err
	}
	if uint32(town.Role.Level) < d.MinimumLevel {
		return zero, false, entryDenied(fmt.Sprintf("太初之路需要达到 %d 级。", d.MinimumLevel))
	}
	if fame < d.MinimumFame {
		return zero, false, entryDenied(fmt.Sprintf("太初之路需要 %d 冒险家名望，当前为 %d。", d.MinimumFame, fame))
	}
	return d, material, nil
}

// The first quest pays a deterministic two-part booster. Only fixed groups
// are eligible here. Selection boxes must retain their separate client choices.
func roadPackage(road *catalog.PrimevalRoad, id uint32) bool {
	if road == nil || road.Loot == nil {
		return false
	}
	switch id {
	case 490044335, 490044336, catalog.RoadReturnedBox, 490044339, 490044343, 490044346, 490044348, 490044355,
		490044358, 490044359, 490044360, 490044361, 490044363, 490044366, 490044367:
		return true
	}
	return false
}

func roadSelection(road *catalog.PrimevalRoad, id uint32) bool {
	return road != nil && road.Loot != nil && (id == catalog.RoadEquipmentChoice || id == 490044342 || id == 490044345 || id == 490044344 || id == 490044347 || id == 490044362)
}

func addRoadStack(road *catalog.PrimevalRoad, use *characters.BoosterUse, template, count int32) bool {
	item, ok := road.Loot.Items[uint32(template)]
	if !ok || template <= 0 || item.ID != uint32(template) || item.ID == use.Template || count < 1 || !item.Stackable {
		return false
	}
	lo, hi, ok := characters.StackableSlotRange(item.Kind)
	if !ok {
		return false
	}
	use.Rewards = append(use.Rewards, characters.BoosterReward{Template: item.ID, Stackable: true, SlotMin: lo, SlotMax: hi, Count: uint32(count), StackLimit: catalog.EffectiveStackLimit(item.StackLimit)})
	return true
}

// The selection table belongs to the event cache. The base item index predates
// it. Validate the complete category before consuming the player's box.
func openRoadSelection(road *catalog.PrimevalRoad, store *characters.Store, role characters.Role, id uint32, p []byte) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	if !roadSelection(road, id) || store == nil || role.ID <= 0 || len(p) < 16 || binary.LittleEndian.Uint32(p[2:]) != 1 {
		return empty, nil, fmt.Errorf("invalid road equipment selection")
	}
	switch id {
	case 490044342, 490044345:
		return roadGearSelection(road, store, role, id, p)
	case 490044344, 490044347, 490044362:
		return roadTrioSelection(road, store, role, id, p)
	}
	box := road.Loot.Items[id]
	slot := binary.LittleEndian.Uint16(p)
	lo, hi, ok := characters.StackableSlotRange(box.Kind)
	if !ok || slot < lo || slot > hi || box.ID != id || !box.Stackable || box.Kind != "[booster selection]" || int32(role.Level) < box.MinimumLevel {
		return empty, nil, fmt.Errorf("invalid road equipment box")
	}
	plan, err := parseSingleSelection(box.Source)
	if err != nil {
		return empty, nil, err
	}
	group, indices, err := plan.choices(p)
	if err != nil || plan.mode != 0 || len(indices) != 3 || len(plan.groups) != 2 || plan.groups[group].Group != "[stackable]" {
		return empty, nil, fmt.Errorf("expected a complete road equipment category")
	}
	use := characters.BoosterUse{Role: role.ID, Slot: slot, Template: id, Origin: "primeval-road-selection"}
	for _, j := range indices {
		row := plan.groups[group].Rows[j]
		if len(row) != 2 || !addRoadStack(road, &use, row[0], row[1]) {
			return empty, nil, fmt.Errorf("unsupported road equipment reward")
		}
	}
	return store.UseBooster(context.Background(), use)
}

func openRoadFixed(road *catalog.PrimevalRoad, store *characters.Store, role characters.Role, slot uint16, id uint32) (characters.Item, []characters.BoosterGranted, error) {
	if road == nil || road.Loot == nil || store == nil || role.ID <= 0 {
		return characters.Item{}, nil, fmt.Errorf("missing road inventory")
	}
	it := road.Loot.Items[id]
	lo, hi, ok := characters.StackableSlotRange(it.Kind)
	if !ok || !(slot >= lo && slot <= hi || slot >= 3 && slot <= 8) || !it.Stackable || it.ID != id || int32(role.Level) < it.MinimumLevel {
		return characters.Item{}, nil, fmt.Errorf("invalid road box or level")
	}
	switch id {
	case 490044343, 490044346, 490044348, 490044355:
		return roadGearBox(road, store, role, slot, id)
	case 490044358, 490044359, 490044360, 490044361:
		return roadTrioBox(road, store, role, slot, id)
	}
	return openRoadPackage(road, store, role.ID, slot, id)
}

// C507 carries the client action type, not the PVF equipment group. The
// inventory item still determines the award, role and enchantment set.
func isRoadSet507(p []byte) bool {
	if len(p) != 80 {
		return false
	}
	action := binary.LittleEndian.Uint32(p[7:])
	return action == 355 || action == 356
}

func roadSet507(road *catalog.PrimevalRoad, store *characters.Store, role characters.Role, p []byte, inTown bool) ([]byte, error) {
	if !inTown || !isRoadSet507(p) || store == nil {
		return nil, fmt.Errorf("invalid road set request")
	}
	slot := binary.LittleEndian.Uint16(p)
	for i, b := range p {
		if i < 2 || (i >= 7 && i < 11) {
			continue
		}
		if i == 63 && b == 1 || i != 63 && b == 0 {
			continue
		}
		return nil, fmt.Errorf("invalid road set count or target")
	}
	items, err := store.Items(context.Background(), role.ID)
	if err != nil {
		return nil, err
	}
	it, ok := findSlotItem(items, 0, slot)
	if !ok || (it.Template != 490044348 && it.Template != 490044355) {
		return nil, fmt.Errorf("missing road set in slot %d", slot)
	}
	if _, _, err = openRoadFixed(road, store, role, slot, it.Template); err != nil {
		return nil, err
	}
	reply := make([]byte, 16)
	reply[0], reply[8] = 1, 1
	copy(reply[1:4], p[:3])
	copy(reply[4:8], p[7:11])
	return reply, nil
}

func openRoadPackage(road *catalog.PrimevalRoad, store *characters.Store, role int64, slot uint16, id uint32) (characters.Item, []characters.BoosterGranted, error) {
	reject := func() (characters.Item, []characters.BoosterGranted, error) {
		return characters.Item{}, nil, fmt.Errorf("incomplete road package %d", id)
	}
	if store == nil || road == nil || road.Loot == nil || !roadPackage(road, id) && id != catalog.RoadReturnCoupon {
		return reject()
	}
	cells := road.Loot.Items[id].Source.Cells
	use := characters.BoosterUse{Role: role, Origin: "primeval-road", Slot: slot, Template: id}
	if id == 490044366 || id == 490044367 {
		// [etc] 1 is the revive wallet. [cera] entries activate account
		// contracts immediately. Do not place either in a normal bag slot.
		group, weight, count, want := "[etc]", int32(10000), int32(10), []uint32{1}
		if id == 490044367 {
			group, weight, count, want = "[cera]", 1000, 1, []uint32{46, 34, 10000390, 2660411}
		}
		for i, c := range cells {
			if c.Text != "[booster info]" {
				continue
			}
			j := i + 1
			for _, reward := range want {
				if j+5 >= len(cells) || cells[j].Text != group || cells[j+1].Value != 1 || cells[j+2].Value != int32(reward) || cells[j+3].Value != weight || cells[j+4].Value != count || cells[j+5].Text != "[/"+group[1:] || (reward != 1 && !store.IsShopContract(reward)) {
					return reject()
				}
				use.Rewards = append(use.Rewards, characters.BoosterReward{Template: reward, Count: uint32(count), Stackable: true})
				j += 6
			}
			if j >= len(cells) || cells[j].Text != "[/booster info]" {
				return reject()
			}
			return store.UseBooster(context.Background(), use)
		}
		return reject()
	}
	if id == catalog.RoadReturnCoupon {
		// Transformation 283 was verified at import. Exchange both inputs
		// for one account box in the same inventory transaction.
		use.Material, use.MaterialCount = catalog.RoadUnlimitedPass, 1
		if !addRoadStack(road, &use, catalog.RoadReturnedBox, 1) {
			return reject()
		}
		return store.UseBooster(context.Background(), use)
	}
	isPackage := id == 490044336 || id == catalog.RoadReturnedBox
	for i, c := range cells {
		if c.Text == "[package data]" && isPackage {
			for j := i + 1; ; j += 2 {
				if j >= len(cells) {
					return reject()
				}
				if cells[j].Text == "[/package data]" {
					break
				}
				if j+1 >= len(cells) || !addRoadStack(road, &use, cells[j].Value, cells[j+1].Value) {
					return reject()
				}
			}
			break
		}
		if c.Text != "[booster info]" || isPackage {
			continue
		}
		for j := i + 1; ; j += 6 {
			if j >= len(cells) {
				return reject()
			}
			if cells[j].Text == "[/booster info]" {
				break
			}
			if j+5 >= len(cells) || (cells[j].Text != "[stackable]" && cells[j].Text != "[etc]") || cells[j+1].Value != 1 || cells[j+3].Value != 1000 || cells[j+5].Text != "[/"+cells[j].Text[1:] || !addRoadStack(road, &use, cells[j+2].Value, cells[j+4].Value) {
				return reject()
			}
		}
		break
	}
	if len(use.Rewards) == 0 {
		return reject()
	}
	return store.UseBooster(context.Background(), use)
}
