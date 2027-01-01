package main

import (
	"context"
	"fmt"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// oathReinforcePackets567 handles C2417 from the 默示之真谛 window.
// CN 56.7.15 request body (16 bytes): byte 0 = target truth level (1..9),
// byte 1 = payment group (1 = 巡礼之印 materials, 2 = gold), byte 2 = option
// slot (0..2, defaults to the first option). Success replies with a 16-byte
// result, the new N2833 oath snapshot and the main inventory snapshot.
func oathReinforcePackets567(store *characters.Store, rules *catalog.OathSelections, table *catalog.OathReinforce567, role characters.Role, plain []byte) ([]gamewire.RaidPacket, error) {
	fail := []gamewire.RaidPacket{gamewire.OathReinforceResult(false)}
	if store == nil || table == nil || role.ID <= 0 {
		return fail, fmt.Errorf("oath reinforcement unavailable")
	}
	if len(plain) < 3 {
		return fail, fmt.Errorf("invalid C2417 length %d", len(plain))
	}
	level := int(plain[0])
	group := int(plain[1])
	option := int(plain[2])
	if group != 1 && group != 2 {
		group = 2
	}
	lv, ok := table.Level(level)
	if !ok {
		return fail, fmt.Errorf("invalid oath reinforcement level %d", level)
	}
	if _, ok = lv.Option(option); !ok {
		option = 0
	}
	opt, ok := lv.Option(option)
	if !ok {
		return fail, fmt.Errorf("missing oath reinforcement option at level %d", level)
	}
	costs, ok := lv.Costs[group]
	if !ok || len(costs) == 0 {
		return fail, fmt.Errorf("missing oath reinforcement cost group %d at level %d", group, level)
	}
	var gold uint32
	var mats []characters.OathReinforceMaterial567
	for _, c := range costs {
		if c.Template == 0 {
			gold = c.Count
		} else {
			mats = append(mats, characters.OathReinforceMaterial567{Template: c.Template, Count: c.Count})
		}
	}
	ctx := context.Background()
	items, err := store.Items(ctx, role.ID)
	if err != nil {
		return fail, err
	}
	var worn uint32
	for _, it := range items {
		if it.Space == 3 && it.Slot == 49 {
			worn = it.Template
			break
		}
	}
	if worn == 0 {
		return fail, fmt.Errorf("未装备誓约")
	}
	if rules != nil {
		if index, _ := rules.Group(worn); index == 0 {
			return fail, fmt.Errorf("当前装备不是誓约")
		}
	}
	state, err := store.ReinforceOath567(ctx, role.ID, worn, level, byte(opt.AbilityType), gold, mats)
	if err != nil {
		return fail, err
	}
	choice, err := store.OathNode(ctx, role.ID, rules, nil)
	if err != nil {
		return fail, err
	}
	latest, err := store.Items(ctx, role.ID)
	if err != nil {
		return fail, err
	}
	goldAfter, err := store.Gold(ctx, role.ID)
	if err != nil {
		return fail, err
	}
	return []gamewire.RaidPacket{
		gamewire.OathReinforceResult(true),
		gamewire.OathSelectionSnapshotReinforced(choice, state[:]),
		{Kind: 0, ID: 13, Body: gamewire.MainInventorySnapshot(latest, goldAfter)},
	}, nil
}
