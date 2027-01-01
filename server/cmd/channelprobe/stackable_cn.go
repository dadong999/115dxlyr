package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

// cnBoxGroup is one reward pool inside [booster info]. Draws independent
// weighted picks are made per opened box.
type cnBoxGroup struct {
	Draws   int
	Entries []catalog.BoosterEntry
}

// cnLabelCell is one [label] followed by its scalar tokens.
type cnLabelCell struct {
	Label  string
	Values []pvf.Token
}

func cnScriptLabels(cells []pvf.Token) []cnLabelCell {
	var out []cnLabelCell
	for _, c := range cells {
		if c.Type == 3 {
			out = append(out, cnLabelCell{Label: c.Text})
			continue
		}
		if len(out) == 0 {
			continue
		}
		out[len(out)-1].Values = append(out[len(out)-1].Values, c)
	}
	return out
}

func cnIntValues(v []pvf.Token) ([]int32, bool) {
	out := make([]int32, len(v))
	for i, c := range v {
		if c.Type != 0 {
			return nil, false
		}
		out[i] = c.Value
	}
	return out, true
}

// cnParseWeightedPool reads one group's ints: optional leading draw count
// when the length is 1 mod 3, then (item, weight, count) triples.
func cnParseWeightedPool(v []int32) (cnBoxGroup, error) {
	draws, off := 1, 0
	if len(v)%3 == 1 {
		draws, off = int(v[0]), 1
	}
	if draws < 1 || draws > 1024 || len(v) <= off || (len(v)-off)%3 != 0 {
		return cnBoxGroup{}, fmt.Errorf("invalid weighted group (%d ints)", len(v))
	}
	g := cnBoxGroup{Draws: draws}
	for i := off; i < len(v); i += 3 {
		item, weight, count := v[i], v[i+1], v[i+2]
		if item <= 0 || weight < 0 || count <= 0 {
			return cnBoxGroup{}, fmt.Errorf("invalid weighted reward")
		}
		if weight == 0 {
			continue
		}
		g.Entries = append(g.Entries, catalog.BoosterEntry{Template: uint32(item), Weight: uint32(weight), Count: uint32(count)})
	}
	if len(g.Entries) == 0 {
		return cnBoxGroup{}, fmt.Errorf("empty weighted group")
	}
	return g, nil
}

// cnBoosterGroups parses every top-level group inside [booster info]. Real
// 56.x scripts use several groups, [cera] as well as [etc], and additional
// draw counts; the strict single-group shop reader rejects all of those.
func cnBoosterGroups(s catalog.Script) ([]cnBoxGroup, error) {
	labels := cnScriptLabels(s.Cells)
	var groups []cnBoxGroup
	inside := false
	for _, lc := range labels {
		switch lc.Label {
		case "[booster info]":
			inside = true
			continue
		case "[/booster info]":
			inside = false
			continue
		}
		if !inside || len(lc.Values) == 0 || len(lc.Label) < 3 || lc.Label[0] != '[' || lc.Label[1] == '/' {
			continue
		}
		switch lc.Label {
		case "[etc]", "[cera]", "[stackable]", "[equipment]", "[creature]", "[emblem]", "[enchant card]", "[booster]", "[booster random]", "[booster item crafting]", "[cera booster]":
		default:
			continue
		}
		vals, ok := cnIntValues(lc.Values)
		if !ok {
			return nil, fmt.Errorf("booster group %s has non-integer values", lc.Label)
		}
		g, err := cnParseWeightedPool(vals)
		if err != nil {
			return nil, fmt.Errorf("booster group %s: %w", lc.Label, err)
		}
		groups = append(groups, g)
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("no booster groups")
	}
	return groups, nil
}

func cnNeedMaterial(s catalog.Script) (uint32, uint32) {
	for _, lc := range cnScriptLabels(s.Cells) {
		if lc.Label != "[need material]" {
			continue
		}
		vals, ok := cnIntValues(lc.Values)
		if ok && len(vals) == 2 && vals[0] > 0 && vals[1] > 0 {
			return uint32(vals[0]), uint32(vals[1])
		}
	}
	return 0, 0
}

// cnSelectionCandidate is one selectable reward row.
type cnSelectionCandidate struct {
	Item  uint32
	Count uint32
}

type cnSelectionKey struct{ A, B byte }

// cnSelectionTable mirrors C# PvfSelectionTable for [booster selection]
// scripts: categories keyed by the pair of leading ints, each holding reward
// rows from the nested [equipment]/[etc]/[stackable]/[cera] blocks.
type cnSelectionTable struct {
	Count      byte
	Categories map[cnSelectionKey][]cnSelectionCandidate
	Order      []cnSelectionKey
}

func cnParseSelectionTable(s catalog.Script) (*cnSelectionTable, error) {
	t := &cnSelectionTable{Categories: map[cnSelectionKey][]cnSelectionCandidate{}}
	labels := cnScriptLabels(s.Cells)
	for _, lc := range labels {
		if lc.Label == "[booster selection num]" {
			vals, ok := cnIntValues(lc.Values)
			if !ok || len(vals) != 1 || vals[0] < 0 || vals[0] > 255 {
				return nil, fmt.Errorf("invalid selection count")
			}
			t.Count = byte(vals[0])
		}
	}
	var active *cnSelectionKey
	for _, lc := range labels {
		switch lc.Label {
		case "[booster select category]":
			vals, ok := cnIntValues(lc.Values)
			if !ok || len(vals) != 2 || vals[0] < 0 || vals[0] > 255 || vals[1] < 0 || vals[1] > 255 {
				return nil, fmt.Errorf("invalid selection category")
			}
			key := cnSelectionKey{byte(vals[0]), byte(vals[1])}
			if _, exists := t.Categories[key]; !exists {
				t.Order = append(t.Order, key)
			}
			active = &key
		case "[/booster select category]":
			active = nil
		default:
			if active == nil {
				continue
			}
			switch lc.Label {
			case "[equipment]", "[etc]", "[stackable]", "[cera]", "[creature]", "[emblem]", "[enchant card]", "[avatar]", "[special avatar]":
			default:
				continue
			}
			vals, ok := cnIntValues(lc.Values)
			if !ok {
				return nil, fmt.Errorf("invalid selection rewards for %s", lc.Label)
			}
			stride := 2
			if lc.Label == "[avatar]" || lc.Label == "[special avatar]" {
				stride = 4
			}
			if len(vals) == 0 || len(vals)%stride != 0 {
				return nil, fmt.Errorf("unsupported selection reward group %s", lc.Label)
			}
			for i := 0; i < len(vals); i += stride {
				if vals[i] <= 0 || vals[i+1] <= 0 {
					return nil, fmt.Errorf("invalid selected reward")
				}
				t.Categories[*active] = append(t.Categories[*active], cnSelectionCandidate{Item: uint32(vals[i]), Count: uint32(vals[i+1])})
			}
		}
	}
	if len(t.Categories) == 0 {
		return nil, fmt.Errorf("empty selection table")
	}
	return t, nil
}

func (t *cnSelectionTable) Required(a, b byte) (int, error) {
	rows, ok := t.Categories[cnSelectionKey{a, b}]
	if !ok || len(rows) == 0 {
		return 0, fmt.Errorf("unknown selection category %d/%d", a, b)
	}
	n := int(t.Count)
	if t.Count == 0 {
		n = len(rows)
	}
	if n > len(rows) || n > 255 {
		return 0, fmt.Errorf("selection exceeds category")
	}
	return n, nil
}

// cnSelectionRequest is the parsed CMD160 selection payload. Layout mirrors
// C# PackageOpenCn115.ParseSelection.
type cnSelectionRequest struct {
	Slot     uint16
	Amount   uint32
	Category cnSelectionKey
	Items    []uint32
}

func cnParseSelectionRequest(body []byte, table *cnSelectionTable) (cnSelectionRequest, error) {
	var out cnSelectionRequest
	if len(body) < 8 {
		return out, fmt.Errorf("truncated selection request")
	}
	out.Slot = binary.LittleEndian.Uint16(body)
	out.Amount = binary.LittleEndian.Uint32(body[2:])
	out.Category = cnSelectionKey{body[6], body[7]}
	required, err := table.Required(out.Category.A, out.Category.B)
	if err != nil {
		return out, err
	}
	itemsEnd := 8 + required*4
	if len(body) < itemsEnd+2 {
		return out, fmt.Errorf("truncated selection choices")
	}
	avatars := int(body[itemsEnd])
	contentEnd := itemsEnd + 1 + avatars*5 + 1
	if len(body) != (contentEnd+7)/8*8 {
		return out, fmt.Errorf("unverified selection choices or padding")
	}
	for _, b := range body[contentEnd-1:] {
		if b != 0 {
			return out, fmt.Errorf("non-zero selection padding")
		}
	}
	if out.Slot < 3 || out.Amount == 0 || out.Amount > 10000 {
		return out, fmt.Errorf("invalid selected package source")
	}
	out.Items = make([]uint32, required)
	for i := range out.Items {
		item := binary.LittleEndian.Uint32(body[8+i*4:])
		if item == 0 || item == ^uint32(0) {
			return out, fmt.Errorf("invalid selected item")
		}
		out.Items[i] = item
	}
	return out, nil
}

func (t *cnSelectionTable) Resolve(req cnSelectionRequest) ([]cnSelectionCandidate, error) {
	rows := append([]cnSelectionCandidate(nil), t.Categories[req.Category]...)
	out := make([]cnSelectionCandidate, 0, len(req.Items))
	for _, item := range req.Items {
		idx := -1
		for i, c := range rows {
			if c.Item == item {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, fmt.Errorf("selected item %d is not in the category", item)
		}
		c := rows[idx]
		rows = append(rows[:idx], rows[idx+1:]...)
		if uint64(c.Count)*uint64(req.Amount) > uint64(^uint32(0)) {
			return nil, fmt.Errorf("selection count overflow")
		}
		c.Count *= req.Amount
		out = append(out, c)
	}
	return out, nil
}

// cnRollPools draws every group per opened box and merges identical rewards
// in first-seen order (C# AddExpandedReward).
func cnRollPools(groups []cnBoxGroup, boxes int) ([]cnSelectionCandidate, error) {
	var order []uint32
	totals := map[uint32]uint64{}
	for _, g := range groups {
		var total uint64
		for _, e := range g.Entries {
			total += uint64(e.Weight)
		}
		if total == 0 {
			return nil, fmt.Errorf("empty weighted group")
		}
		for n := 0; n < g.Draws*boxes; n++ {
			pick, err := rollBooster(g.Entries)
			if err != nil {
				return nil, err
			}
			if pick.Template == 0 {
				continue
			}
			if _, seen := totals[pick.Template]; !seen {
				order = append(order, pick.Template)
			}
			totals[pick.Template] += uint64(pick.Count)
			if totals[pick.Template] > uint64(^uint32(0)) {
				return nil, fmt.Errorf("reward count overflow")
			}
		}
	}
	out := make([]cnSelectionCandidate, 0, len(order))
	for _, tpl := range order {
		out = append(out, cnSelectionCandidate{Item: tpl, Count: uint32(totals[tpl])})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty box result")
	}
	return out, nil
}

// cnBuildRewards converts reward rows into the storage transaction shape.
func cnBuildRewards(rows []cnSelectionCandidate, resolve func(uint32) (catalog.Item, bool)) ([]characters.BoosterReward, error) {
	rewards := make([]characters.BoosterReward, 0, len(rows))
	for _, r := range rows {
		if r.Item == 1 {
			// Template 1 is the revive coin handled directly by UseBooster.
			rewards = append(rewards, characters.BoosterReward{Template: 1, Count: r.Count, Stackable: true})
			continue
		}
		def, known := resolve(r.Item)
		rw := characters.BoosterReward{Template: r.Item, Count: r.Count, Durability: def.Durability}
		switch {
		case r.Item == 2:
			return nil, fmt.Errorf("booster reward template 2 is not an item in the current PVF")
		case !known:
			return nil, fmt.Errorf("booster reward %d is absent from the catalog", r.Item)
		case def.Stackable:
			rw.Stackable = true
			rw.StackLimit = def.StackLimit
			min, max, ok := characters.StackableSlotRange(def.Kind)
			if !ok {
				return nil, fmt.Errorf("booster reward %d kind %q has no sourced bag page", r.Item, def.Kind)
			}
			rw.SlotMin, rw.SlotMax = min, max
		}
		rewards = append(rewards, rw)
	}
	return rewards, nil
}

// cnOpenGenericBox opens a [booster]/[booster selection] script that the
// strict shop/box catalog could not project (multiple groups, [cera] groups,
// selection tables). Selection requests carry the chosen item ids in the
// CMD160 payload; plain booster requests just ignore it and roll once.
func cnOpenGenericBox(store *characters.Store, role int64, slot uint16, template uint32, def catalog.Item, plain []byte, amount uint32, resolve func(uint32) (catalog.Item, bool)) (characters.Item, []characters.BoosterGranted, error) {
	kindTokens := catalog.SectionTokens(def.Source, "[stackable type]")
	if len(kindTokens) == 0 || kindTokens[0].Type != 6 {
		return characters.Item{}, nil, fmt.Errorf("booster %d has no stackable type", template)
	}
	kind := kindTokens[0].Text
	if amount == 0 {
		amount = 1
	}
	if amount > 100 {
		return characters.Item{}, nil, fmt.Errorf("box batch outside bounded request limit")
	}
	material, materialPer := cnNeedMaterial(def.Source)
	var rewards []characters.BoosterReward
	var err error
	switch kind {
	case "[booster selection]":
		table, parseErr := cnParseSelectionTable(def.Source)
		if parseErr != nil {
			return characters.Item{}, nil, parseErr
		}
		req, parseErr := cnParseSelectionRequest(plain, table)
		if parseErr != nil {
			return characters.Item{}, nil, parseErr
		}
		if req.Slot != slot {
			return characters.Item{}, nil, fmt.Errorf("selection slot mismatch")
		}
		rows, resolveErr := table.Resolve(req)
		if resolveErr != nil {
			return characters.Item{}, nil, resolveErr
		}
		rewards, err = cnBuildRewards(rows, resolve)
	case "[booster]", "[booster random]", "[booster item crafting]", "[cera booster]":
		groups, parseErr := cnBoosterGroups(def.Source)
		if parseErr != nil {
			return characters.Item{}, nil, parseErr
		}
		rows, rollErr := cnRollPools(groups, int(amount))
		if rollErr != nil {
			return characters.Item{}, nil, rollErr
		}
		rewards, err = cnBuildRewards(rows, resolve)
	default:
		return characters.Item{}, nil, fmt.Errorf("box kind %s is not a booster", kind)
	}
	if err != nil {
		return characters.Item{}, nil, err
	}
	if material != 0 {
		materialPer *= amount
	}
	origin := fmt.Sprintf("booster:%d:%d:%d", role, template, time.Now().UnixNano())
	return store.UseBooster(context.Background(), characters.BoosterUse{
		Count: amount, Role: role, Origin: origin, Slot: slot, Template: template,
		Material: material, MaterialCount: materialPer, Rewards: rewards,
	})
}

func cnIsBoosterKind(kind string) bool {
	switch kind {
	case "[booster]", "[booster random]", "[booster item crafting]", "[cera booster]":
		return true
	}
	return false
}

func cnHasSelectCategory(s catalog.Script) bool {
	for _, lc := range cnScriptLabels(s.Cells) {
		if lc.Label == "[booster select category]" {
			return true
		}
	}
	return false
}
