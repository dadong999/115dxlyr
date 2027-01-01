package main

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
	"dnflocal/internal/world"
	"encoding/binary"
	"fmt"
	"slices"
	"time"
)

func loadEventExchange567(path string, g *catalog.Gameplay, t *catalog.UpgradeTicketCatalog, eq *catalog.PVFEquipmentLookup, ordinary *catalog.OrdinaryEnchant, med *shopMedicines, fatigue *catalog.FatiguePotions, report func(map[string]any)) (*catalog.EventExchangeRules567, error) {
	a, e := pvf.OpenScriptCache(path)
	if e != nil {
		return nil, e
	}
	defer a.Close()
	r, e := catalog.ImportEventExchange567(a)
	if e != nil {
		return nil, e
	}
	if t == nil || eq == nil || !t.Source.PermanentItems || med == nil || fatigue == nil {
		return nil, fmt.Errorf("event exchange requires current permanent item catalog")
	}
	items := map[uint32]catalog.Item{}
	var timed []uint32
	include := func(id uint32, action bool) {
		it := r.Items[id]
		if action {
			it.Source = catalog.EventExchangeUseScript567(it)
		}
		items[id] = it
		timed = append(timed, id)
	}
	// Actual currencies and deterministic rewards are required by existing
	// already-earned mission mail as well as new shop purchases.
	for _, id := range []uint32{catalog.DestinyExchangeCoin567, catalog.PrimevalExchangeCoin567, 490043214} {
		include(id, false)
	}
	if e = r.MarkReady(490043850); e != nil {
		return nil, e
	}
	include(490043850, true)
	if e = eq.BindEventExchangeTitle567(r); e == nil {
		include(400331134, false)
		include(490044461, true)
		_ = r.MarkReady(490044461)
	} else {
		report(map[string]any{"kind": "event_exchange_blocked", "item": 490044461, "error": e.Error()})
	}
	// One simple single-choice stackable emblem category. Validate all children
	// and their actual bag type before enabling purchase.
	sel := r.Items[490043858]
	valid := true
	children := map[uint32]bool{}
	block := false
	for i := 0; i < len(sel.Source.Cells); i++ {
		v := sel.Source.Cells[i]
		if v.Text == "[stackable]" {
			block = true
			continue
		}
		if v.Text == "[/stackable]" {
			block = false
			continue
		}
		if block && v.Type == 0 {
			if i+1 >= len(sel.Source.Cells) || sel.Source.Cells[i+1].Value != 1 {
				valid = false
				break
			}
			id := uint32(v.Value)
			i++
			it, ok := r.Items[id]
			if !ok || it.Kind != "[avatar emblem]" || !it.Stackable {
				valid = false
				break
			}
			children[id] = true
		}
	}
	mode := catalog.SectionTokens(sel.Source, "[booster selection num]")
	if valid && len(children) == 23 && len(mode) == 1 && mode[0].Value == 1 {
		for id := range children {
			include(id, false)
		}
		include(490043858, true)
		_ = r.MarkReady(490043858)
	} else {
		report(map[string]any{"kind": "event_exchange_blocked", "item": 490043858, "error": "selector child or count validation"})
	}
	for _, id := range []uint32{490043860, 490043861, 490044377} {
		if rule, err := catalog.EventExchangeMedicine567(r.Items[id]); err == nil {
			med.client[id] = rule
			include(id, true)
			_ = r.MarkReady(id)
		} else {
			report(map[string]any{"kind": "event_exchange_blocked", "item": id, "error": err.Error()})
		}
	}
	if rule, err := catalog.EventExchangeFatigue567(r.Items[490044371]); err == nil {
		med.client[490044371] = catalog.ShopMedicine{}
		med.fatigue.Items[490044371] = rule
		if fatigue.Items == nil {
			fatigue.Items = map[uint32]catalog.FatiguePotion{}
		}
		fatigue.Items[490044371] = rule
		include(490044371, true)
		_ = r.MarkReady(490044371)
	} else {
		report(map[string]any{"kind": "event_exchange_blocked", "item": 490044371, "error": err.Error()})
	}
	if ordinary != nil {
		if err := ordinary.BindEventExchangeOrbs567(r); err == nil {
			for _, id := range []uint32{490044509, 10407646} {
				include(id, false)
			}
			for _, id := range []uint32{490044375, 490044376} {
				include(id, true)
				_ = r.MarkReady(id)
			}
		} else {
			report(map[string]any{"kind": "event_exchange_blocked", "items": []uint32{490044375, 490044376}, "error": err.Error()})
		}
	}
	t.RegisterSeason567(g, items, timed)
	ready := []uint32{}
	blocked := []uint32{}
	seen := map[uint32]bool{}
	for _, rows := range r.Offers {
		for _, row := range rows {
			if seen[row.Template] {
				continue
			}
			seen[row.Template] = true
			if r.Ready(row.Template) {
				ready = append(ready, row.Template)
			} else {
				blocked = append(blocked, row.Template)
			}
		}
	}
	slices.Sort(ready)
	slices.Sort(blocked)
	report(map[string]any{"kind": "event_exchange_loaded_567", "ready": ready, "unavailable": blocked, "source": catalog.EventExchangeSource567})
	return r, nil
}
func eventExchangeRequest567(p []byte) bool {
	return len(p) >= 12 && catalog.EventExchangeShop567(binary.LittleEndian.Uint32(p[8:]))
}
func eventExchangeLocation567(s *world.Session, shop uint32, road *catalog.PrimevalRoad, destiny bool, channelType int) bool {
	if s == nil || s.Transient || s.Store == nil || s.Role.ID <= 0 {
		return false
	}
	p := s.Position
	switch shop {
	case catalog.DestinyExchangeShop567:
		return destiny && channelType == 22 && p.Town == 38 && p.Area == 1
	case catalog.PrimevalExchangeSeria567:
		if road == nil || p.Town != 38 || p.Area != 1 || s.Role.Level < 115 || s.Catalog == nil {
			return false
		}
		qs, e := s.Store.Quests(context.Background(), s.Role.ID, s.Catalog.Source.Checksum)
		return e == nil && slices.ContainsFunc(qs, func(q characters.QuestState) bool {
			return q.ID == catalog.PrimevalRoadIntro && q.Status == "completed" && q.Remaining == 0
		})
	case catalog.PrimevalExchangeTown567:
		return road != nil && p.Town == catalog.PrimevalRoadTown && p.Area == 0 && s.Role.Level >= 115
	}
	return false
}
func eventInventorySnapshot567(rows []characters.Item) ([]byte, error) {
	if len(rows) > 64 {
		return nil, fmt.Errorf("space44 capacity")
	}
	out := make([]gamewire.ItemRecord, 0, len(rows))
	seen := map[uint16]bool{}
	for _, v := range rows {
		if v.Space != 44 || v.Slot >= 64 || v.Template <= 1 || v.Quantity == 0 || seen[v.Slot] {
			return nil, fmt.Errorf("invalid space44 row")
		}
		seen[v.Slot] = true
		var b gamewire.ItemRecord
		if len(v.State) == 212 {
			if binary.LittleEndian.Uint16(v.State) != v.Slot || binary.LittleEndian.Uint32(v.State[2:]) != v.Template || binary.LittleEndian.Uint32(v.State[6:]) != v.Quantity {
				return nil, fmt.Errorf("invalid recovered space44 state")
			}
			copy(b[:], v.State)
		} else {
			b = gamewire.InventoryStateRecord(v)
		}
		out = append(out, b)
	}
	return gamewire.ItemList(44, out, true), nil
}
func sendEventExchangeCounts567(store *characters.Store, role int64, rules *catalog.EventExchangeRules567, now time.Time, query bool, send func(byte, uint16, []byte) error) error {
	rows, e := store.EventExchangeCounts567(context.Background(), role, rules, now)
	if e != nil {
		return e
	}
	g := gamewire.ShopPurchaseGroup{Kind: 3}
	slices.SortFunc(rows, func(a, b characters.EventExchangeCount567) int {
		if a.Template < b.Template {
			return -1
		}
		if a.Template > b.Template {
			return 1
		}
		return 0
	})
	for _, v := range rows {
		g.Slotted = append(g.Slotted, gamewire.ShopPurchaseRecord{ItemID: v.Template, SlotValue: v.Spent})
	}
	body := gamewire.ShopPurchaseCounts([]gamewire.ShopPurchaseGroup{g})
	if query {
		return send(1, 707, body)
	}
	return send(0, 1569, body[1:])
}
func eventExchangeBuy567(store *characters.Store, role characters.Role, rules *catalog.EventExchangeRules567, body []byte, key string, allowed bool, now time.Time, send func(byte, uint16, []byte) error, report func(map[string]any)) bool {
	ctx := context.Background()
	req, e := characters.DecodeEventExchangeBuy567(body)
	var result characters.EventExchangeResult567
	if e == nil && !allowed {
		e = fmt.Errorf("event vendor is not available here")
	}
	if e == nil {
		result, e = store.BuyEventExchange567(ctx, role, rules, req, key, now)
	}
	if e != nil {
		report(map[string]any{"kind": "event_exchange_rejected", "shop": req.Shop, "item": req.Template, "error": e.Error()})
		return send(1, 21, characters.Refusal()) == nil
	}
	secondary, e := store.SecondaryCurrency(ctx, role.ID)
	if e != nil {
		return false
	}
	cash, e := store.StoredCera(ctx, role.ID)
	if e != nil {
		return false
	}
	if send(1, 21, gamewire.BoughtItem(result.Gold, result.Item, secondary, cash)) != nil {
		return false
	}
	items, e := store.Items(ctx, role.ID)
	if e != nil {
		return false
	}
	gold, e := store.Gold(ctx, role.ID)
	if e != nil || send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
		return false
	}
	rows, _, e := store.EventAccountInventory567(ctx, role.ID)
	if e != nil {
		return false
	}
	snapshot, e := eventInventorySnapshot567(rows)
	if e != nil || send(0, 13, snapshot) != nil {
		return false
	}
	return sendEventExchangeCounts567(store, role.ID, rules, now, false, send) == nil
}
func openEventExchangeBoxWire567(s *characters.Store, role characters.Role, r *catalog.EventExchangeRules567, template uint32, body []byte, key string, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	if template == 490043858 {
		if len(body) != 16 || binary.LittleEndian.Uint32(body[2:]) != 1 || body[6] != 0 || body[7] != 0 || binary.LittleEndian.Uint32(body[12:]) != 0 {
			return empty, nil, fmt.Errorf("invalid single emblem choice")
		}
		return s.OpenEventExchangeBox567(context.Background(), role.ID, r, binary.LittleEndian.Uint16(body), template, 1, binary.LittleEndian.Uint32(body[8:]), key)
	}
	slot, count, e := decodeBoosterWithPermit567(body, permits)
	if e != nil {
		return empty, nil, e
	}
	return s.OpenEventExchangeBox567(context.Background(), role.ID, r, slot, template, count, 0, key, permits...)
}
