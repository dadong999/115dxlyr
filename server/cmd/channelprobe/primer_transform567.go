package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"sort"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

type primerRow567 struct {
	space byte
	slot  uint16
	item  uint32
}
type primerRequest567 struct {
	group          int32
	rows           map[uint16]primerRow567
	single, caller byte
}

func parsePrimer567(b []byte) (primerRequest567, error) {
	r := primerRequest567{rows: map[uint16]primerRow567{}}
	if len(b) != 191 && len(b) != 192 {
		return r, fmt.Errorf("invalid C2381 length")
	}
	r.group = int32(binary.LittleEndian.Uint32(b[1:5]))
	r.single, r.caller = b[189], b[190]
	if (r.group != 1 && r.group != 2) || r.single > 1 {
		return r, fmt.Errorf("invalid primer payment or window")
	}
	read := func(dst uint16, o int) error {
		row := primerRow567{b[o], binary.LittleEndian.Uint16(b[o+1:]), binary.LittleEndian.Uint32(b[o+3:])}
		if row.item == 0 || row.item == ^uint32(0) {
			return nil
		}
		if row.space != 0 && row.space != 3 || row.slot > 32767 {
			return fmt.Errorf("invalid primer row source")
		}
		r.rows[dst] = row
		return nil
	}
	if e := read(49, 5); e != nil {
		return r, e
	}
	for i := uint16(0); i < 11; i++ {
		if e := read(38+i, 24+int(i)*15); e != nil {
			return r, e
		}
	}
	if len(r.rows) == 0 {
		return r, fmt.Errorf("empty primer exchange")
	}
	return r, nil
}
func (r primerRequest567) result(ok bool) []byte {
	if ok {
		return []byte{1, 0, 0, 0, 0, r.single, r.caller, 0}
	}
	b := make([]byte, 16)
	binary.LittleEndian.PutUint16(b[1:], 19)
	b[7], b[8] = r.single, r.caller
	return b
}
func primerCosts567(rules []armorySection) map[armoryRecipe]armoryCost {
	out := map[armoryRecipe]armoryCost{}
	rarity := map[string]uint32{"rare": 2, "unique": 3, "legendary": 6, "epic": 4, "primeval": 8}
	for _, r := range rules {
		if r.Name != "need primer materials" {
			continue
		}
		for _, info := range r.Children {
			var level uint32
			var qual string
			var cost []armorySection
			for _, f := range info.Children {
				if f.Name == "condition" && len(f.Values) == 2 {
					json.Unmarshal(f.Values[0], &level)
					json.Unmarshal(f.Values[1], &qual)
				}
				if f.Name == "cost" {
					cost = f.Children
				}
			}
			if level != 115 || rarity[qual] == 0 {
				continue
			}
			for _, g := range cost {
				if g.Name != "group" || len(g.Values) != 3 {
					continue
				}
				var v [3]uint32
				valid := true
				for i, x := range g.Values {
					if json.Unmarshal(x, &v[i]) != nil {
						valid = false
					}
				}
				if valid && (v[0] == 1 || v[0] == 2) && v[2] > 0 && (v[1] == 0 || v[1] == 10401346) {
					out[armoryRecipe{rarity[qual], int32(v[0])}] = armoryCost{v[1], v[2]}
				}
			}
		}
	}
	return out
}
func (a *armoryCatalog) changePrimer567(store *characters.Store, role characters.Role, key string, body []byte, season catalog.OathSeason567, ready, useVault bool) ([]byte, error) {
	req, e := parsePrimer567(body)
	if e != nil {
		return req.result(false), e
	}
	if !ready || a == nil || a.equipment == nil || role.Level < 115 || len(a.primerCosts) == 0 || oathSet567.rules == nil {
		return req.result(false), fmt.Errorf("primer unavailable")
	}
	mist, e := a.equipment.SeasonMistOaths()
	if e != nil {
		return req.result(false), e
	}
	awaken, e := catalog.LoadEquipmentAwaken567()
	if e != nil {
		return req.result(false), e
	}
	e = store.ChangePrimer567(context.Background(), role.ID, key, body, req.result(true), a.initial, season, useVault, func(items []characters.Item, stock map[uint32]uint32, used map[uint32]bool, level byte, mistLevel uint32) (characters.PrimerPlan567, error) {
		return a.planPrimer567(req, items, stock, used, level, mistLevel, mist, awaken)
	})
	return req.result(e == nil), e
}
func (a *armoryCatalog) planPrimer567(req primerRequest567, items []characters.Item, stock map[uint32]uint32, used map[uint32]bool, level byte, mistLevel uint32, mist map[uint32]uint32, awaken catalog.EquipmentAwaken567) (characters.PrimerPlan567, error) {
	plan := characters.PrimerPlan567{Costs: map[uint32]uint32{}, Refunds: map[uint32]uint32{}}
	var mistID, threshold uint32
	mistSet := map[uint32]bool{}
	for lev, id := range mist {
		mistSet[id] = true
		if lev <= mistLevel && lev > threshold {
			threshold, mistID = lev, id
		}
	}
	wanted := map[uint16]primerRow567{}
	for dst, r := range req.rows {
		wanted[dst] = r
	}
	if row, ok := wanted[49]; ok {
		if mistSet[row.item] && row.item != mistID {
			return plan, fmt.Errorf("mist oath level unavailable")
		}
		if mistID != 0 && !mistSet[row.item] {
			group, points := oathSet567.rules.Points(row.item, 0)
			_, mistPoints := oathSet567.rules.Points(mistID, 0)
			if group == 0 || points == 0 || mistPoints == 0 {
				return plan, fmt.Errorf("invalid oath points")
			}
			if points < mistPoints {
				row.item = mistID
				wanted[49] = row
			}
		}
	}
	worn := map[uint16]characters.Item{}
	bag := map[uint16]characters.Item{}
	for _, it := range items {
		if it.Space == 3 && catalog.IsOathSlot(it.Slot) {
			worn[it.Slot] = it
		} else if it.Space == 0 {
			bag[it.Slot] = it
		}
	}
	valid := func(it characters.Item, dst uint16) bool {
		d, ok := a.equipment.Item(it.Template)
		return ok && it.ID > 0 && catalog.OathSlotFits(d, dst, level) && (len(it.State) == 0 || (len(it.State) == 212 && binary.LittleEndian.Uint32(it.State[2:]) == it.Template && it.State[13] == 0 && it.State[109] == 0))
	}
	// Sorted row order, pre-reserve every unchanged item and every claimed source.
	var order []uint16
	for dst, row := range wanted {
		d, ok := a.equipment.Item(row.item)
		if !ok || !catalog.OathSlotFits(d, dst, level) || (!a.primerAllowed[row.item] && row.item != mistID) {
			return plan, fmt.Errorf("invalid primer target %d for %d", row.item, dst)
		}
		order = append(order, dst)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	changed := map[uint16]bool{}
	claimed := map[int64]bool{}
	for _, dst := range order {
		if worn[dst].Template == wanted[dst].item {
			claimed[worn[dst].ID] = true
		} else {
			changed[dst] = true
		}
	}
	type target struct {
		source      characters.Item
		stock, free bool
		next        characters.Item
		charge      bool
	}
	alloc := map[uint16]target{}
	cloneMove := func(it characters.Item, space byte, slot uint16) characters.Item {
		d := it
		d.Space = space
		d.Slot = slot
		d.State = append([]byte(nil), it.State...)
		if len(d.State) == 0 {
			d.State = make([]byte, 212)
			binary.LittleEndian.PutUint32(d.State[2:], it.Template)
			binary.LittleEndian.PutUint16(d.State[11:], it.Durability)
		}
		binary.LittleEndian.PutUint16(d.State, slot)
		return d
	}
	// reserve explicit worn graph edges first. No source from an unchanged row.
	for _, dst := range order {
		if !changed[dst] {
			continue
		}
		r := wanted[dst]
		if r.space == 3 && r.slot != dst && changed[r.slot] {
			it := worn[r.slot]
			if it.Template == r.item && !claimed[it.ID] && valid(it, dst) {
				claimed[it.ID] = true
				alloc[dst] = target{source: it, next: cloneMove(it, 3, dst)}
			}
		}
	}
	remaining := map[uint32]uint32{}
	for id, n := range stock {
		remaining[id] = n
	}
	for _, dst := range order {
		if !changed[dst] || alloc[dst].next.Template != 0 {
			continue
		}
		r := wanted[dst]
		// Reuse a displaced same-template stone, matching old native transform.
		for _, src := range order {
			if src == dst || !changed[src] {
				continue
			}
			it := worn[src]
			if it.Template == r.item && !claimed[it.ID] && valid(it, dst) {
				claimed[it.ID] = true
				alloc[dst] = target{source: it, next: cloneMove(it, 3, dst)}
				break
			}
		}
		if alloc[dst].next.Template != 0 {
			continue
		}
		pick := func(it characters.Item) bool {
			if it.Template != r.item || claimed[it.ID] || !valid(it, dst) {
				return false
			}
			claimed[it.ID] = true
			delete(used, uint32(it.Slot))
			alloc[dst] = target{source: it, next: cloneMove(it, 3, dst), charge: !mistSet[r.item]}
			return true
		}
		if r.space == 0 && r.slot >= 3 && r.slot <= 64 && pick(bag[r.slot]) {
			continue
		}
		if remaining[r.item] > 0 || r.item == mistID {
			// A season-generated mist item must reuse an already owned virtual
			// instance rather than create a second one on each transformation.
			if r.item == mistID {
				for slot := uint16(3); slot <= 64; slot++ {
					if pick(bag[slot]) {
						break
					}
				}
				if alloc[dst].next.Template != 0 {
					continue
				}
			}
			st := make([]byte, 212)
			binary.LittleEndian.PutUint16(st, dst)
			binary.LittleEndian.PutUint32(st[2:], r.item)
			binary.LittleEndian.PutUint32(st[6:], 999999995)
			stockUse := r.item != mistID
			if stockUse {
				remaining[r.item]--
				st[123] = 0x80
			}
			alloc[dst] = target{stock: stockUse, free: !stockUse, next: characters.Item{Template: r.item, Space: 3, Slot: dst, State: st}, charge: stockUse}
			continue
		}
		for slot := uint16(3); slot <= 64; slot++ {
			if pick(bag[slot]) {
				break
			}
		}
		if alloc[dst].next.Template == 0 {
			return plan, fmt.Errorf("primer stock unavailable %d", r.item)
		}
	}
	// The current CN UI explicitly returns prior star stones to the journal.
	// First transfer tuning to same-rarity newly selected targets, preferring
	// the original slot then cross-slot. A tuned target is never overwritten.
	transferred := map[int64]bool{}
	transfer := func(src, dst uint16) bool {
		old := worn[src]
		t := alloc[dst]
		if old.ID <= 0 || claimed[old.ID] || transferred[old.ID] || len(old.State) != 212 || old.State[197] == 0 || len(t.next.State) != 212 || t.next.State[197] != 0 {
			return false
		}
		x, ok := a.equipment.Item(old.Template)
		y, yes := a.equipment.Item(t.next.Template)
		if !ok || !yes || x.Kind != "[primer]" || y.Kind != "[primer]" || armoryValue(x, "[rarity]") != armoryValue(y, "[rarity]") {
			return false
		}
		t.next.State[197] = old.State[197]
		alloc[dst] = t
		transferred[old.ID] = true
		return true
	}
	for _, dst := range order {
		if changed[dst] {
			transfer(dst, dst)
		}
	}
	for _, src := range order {
		if changed[src] {
			for _, dst := range order {
				if changed[dst] && transfer(src, dst) {
					break
				}
			}
		}
	}
	for _, dst := range order {
		if !changed[dst] {
			continue
		}
		t := alloc[dst]
		old := worn[dst]
		if t.charge {
			d, _ := a.equipment.Item(t.next.Template)
			cost, ok := a.primerCosts[armoryRecipe{armoryValue(d, "[rarity]"), req.group}]
			if !ok {
				return plan, fmt.Errorf("missing primer cost")
			}
			cost = a.transformPrice(cost)
			plan.Costs[cost.item] += cost.amount
		}
		if old.ID > 0 && !claimed[old.ID] {
			if !valid(old, dst) {
				return plan, fmt.Errorf("protected displaced primer")
			}
			if dst != 49 {
				if !characters.PrimerJournalSafe567(old) {
					return plan, fmt.Errorf("prior primer has extra state, cannot safely register")
				}
				if len(old.State) == 212 && old.State[197] > 0 && !transferred[old.ID] {
					refund, e := awaken.RefundForPrimer567(old.Template, old.State[197])
					if e != nil {
						return plan, e
					}
					for id, n := range refund {
						if n > ^uint32(0)-plan.Refunds[id] {
							return plan, fmt.Errorf("primer refund overflow")
						}
						plan.Refunds[id] += n
					}
				}
				oldDef, _ := a.equipment.Item(old.Template)
				max, e := a.limit(oldDef)
				if e != nil {
					return plan, e
				}
				plan.Returns = append(plan.Returns, characters.PrimerReturn567{Source: old, Maximum: max})
			} else {
				// Native ordinary oath entries are one-copy journal registrations,
				// whereas season mist is a dynamically granted account entitlement.
				// Neither should remain as a second independently claimable bag item.
				if !characters.PrimerJournalSafe567(old) || len(old.State) == 212 && old.State[197] != 0 {
					return plan, fmt.Errorf("prior oath has extra state, cannot safely register")
				}
				if mistSet[old.Template] {
					plan.Returns = append(plan.Returns, characters.PrimerReturn567{Source: old, VirtualMist: true})
				} else {
					if !a.primerAllowed[old.Template] {
						return plan, fmt.Errorf("prior oath is not in journal")
					}
					def, ok := a.equipment.Item(old.Template)
					if !ok || def.Kind != "[oath]" {
						return plan, fmt.Errorf("invalid prior oath")
					}
					maximum, e := a.limit(def)
					if e != nil || maximum != 1 {
						return plan, fmt.Errorf("invalid oath journal maximum")
					}
					plan.Returns = append(plan.Returns, characters.PrimerReturn567{Source: old, Maximum: maximum})
				}
			}
		}
		if t.source.ID > 0 {
			plan.Moves = append(plan.Moves, characters.PrimerMove567{Source: t.source, Destination: t.next})
		} else {
			plan.Creates = append(plan.Creates, characters.PrimerCreate567{Item: t.next, Stock: t.stock})
		}
	}

	return plan, nil
}
