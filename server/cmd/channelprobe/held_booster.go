package main

import (
	"context"
	"fmt"
	"strings"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

func heldBooster(template uint32) bool {
	switch template {
	case 490043208, 490709028, 10417785:
		return true
	}
	return false
}

// For these held packages the source has two independent groups, or a
// duplicate-protected oath pool with a distinct fallback. Never flatten them
// into an ordinary single-draw box.
func heldBoosterGroups(box catalog.Item, job string) ([][]catalog.BoosterEntry, error) {
	id := box.ID
	var path string
	switch id {
	case 490043208, 490043438:
		path = fmt.Sprintf("stackable/490043001/chn_%d.stk", id)
	case 490709028:
		path = "stackable/cash/chn_490709028.stk"
	case 10417785:
		path = "stackable/10417001/10417785.stk"
	default:
		return nil, fmt.Errorf("unknown held booster")
	}
	if box.Source.Path != path || !box.Stackable || box.Kind != "[booster]" || box.MinimumLevel != 1 {
		return nil, fmt.Errorf("invalid held booster identity")
	}
	raw := box.Source.Cells
	s := box.Source
	s.Cells = nil
	seen := map[string]bool{}
	nums := func(v []pvf.Token, w ...int32) bool {
		if len(v) != len(w) {
			return false
		}
		for i, x := range w {
			if v[i].Type != 0 || v[i].Value != x {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(raw); {
		start := i
		if raw[i].Type != 3 {
			return nil, fmt.Errorf("invalid held booster field")
		}
		k := raw[i].Text
		i++
		for i < len(raw) && raw[i].Type != 3 {
			i++
		}
		v := raw[start+1 : i]
		valid := false
		switch k {
		case "[usable job]":
			if id == 490709028 {
				valid = len(v) == 2 && v[0].Type == 6 && v[0].Text == "[swordman]" && v[1].Type == 6 && v[1].Text == "[demonic swordman]" && (job == v[0].Text || job == v[1].Text)
				if valid {
					s.Cells = append(s.Cells, raw[start], pvf.Token{Type: 6, Text: "[all]"})
				}
			} else {
				valid = len(v) == 1 && v[0].Type == 6 && v[0].Text == "[all]"
				if valid {
					s.Cells = append(s.Cells, raw[start:i]...)
				}
			}
		case "[mulit open limit]":
			valid = id == 10417785 && nums(v, 1)
		case "[oath item booster]":
			valid = id == 10417785 && nums(v, 1)
		case "[instantly open]":
			valid = id == 10417785 && len(v) == 0
		case "[alternative booster info]":
			valid = id == 10417785 && nums(v, 10419540, 1000, 1)
		case "[/alternative booster info]":
			valid = id == 10417785 && seen["[alternative booster info]"] && len(v) == 0
		case "[additional effect ani]":
			valid = (id == 490043208 || id == 10417785) && len(v) == 1 && v[0].Type == 6 && strings.EqualFold(v[0].Text, "equipment\\character\\common\\Oath\\Oath_effect.ani")
		case "[action usable place]":
			valid = id == 490709028 && len(v) == 2 && v[0].Type == 6 && v[0].Text == "[village]" && v[1].Type == 6 && v[1].Text == "[seria room]"
		case "[/action usable place]":
			valid = id == 490709028 && seen["[action usable place]"] && len(v) == 0
		default:
			s.Cells = append(s.Cells, raw[start:i]...)
			continue
		}
		if !valid || seen[k] {
			return nil, fmt.Errorf("invalid held booster condition %s", k)
		}
		seen[k] = true
	}
	if !seen["[usable job]"] || seen["[mulit open limit]"] != (id == 10417785) ||
		seen["[oath item booster]"] != (id == 10417785) || seen["[instantly open]"] != (id == 10417785) ||
		seen["[alternative booster info]"] != (id == 10417785) || seen["[/alternative booster info]"] != (id == 10417785) ||
		seen["[additional effect ani]"] != (id == 490043208 || id == 10417785) ||
		seen["[action usable place]"] != (id == 490709028) || seen["[/action usable place]"] != (id == 490709028) {
		return nil, fmt.Errorf("missing held booster condition")
	}
	groups, e := catalog.ActivityBoosterGroups(s)
	if e != nil {
		return nil, e
	}
	if id == 10417785 {
		if len(groups) != 1 || len(groups[0]) != 12 {
			return nil, fmt.Errorf("invalid oath pool size")
		}
		seenID := map[uint32]bool{}
		for _, r := range groups[0] {
			if r.Count != 1 || r.Weight != 10000 || seenID[r.Template] {
				return nil, fmt.Errorf("invalid oath reward")
			}
			seenID[r.Template] = true
		}
		return groups, nil
	}
	wants := map[uint32][]catalog.BoosterEntry{
		490043208: {{Template: 490043207, Weight: 1000, Count: 1}, {Template: 490043202, Weight: 1000, Count: 1}},
		490043438: {{Template: 490043425, Weight: 1000, Count: 1}, {Template: 490043319, Weight: 1000, Count: 10}},
		490709028: {{Template: 490709029, Weight: 10000, Count: 1}, {Template: 490709030, Weight: 10000, Count: 1}},
	}[id]
	if len(groups) != len(wants) {
		return nil, fmt.Errorf("incomplete fixed held package")
	}
	for j, r := range wants {
		if len(groups[j]) != 1 || groups[j][0] != r {
			return nil, fmt.Errorf("unexpected fixed held package reward")
		}
	}
	return groups, nil
}

func openHeldBooster(store *characters.Store, role characters.Role, slot uint16, count uint32, box catalog.Item, tickets *catalog.UpgradeTicketCatalog, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	if store == nil || role.ID <= 0 || tickets == nil || !tickets.Source.PermanentItems || !permanentItems || !boosterBatchAllowed567(box.ID, count, permits) || int32(role.Level) < box.MinimumLevel {
		return empty, nil, fmt.Errorf("invalid held booster request")
	}
	lo, hi, ok := characters.StackableSlotRange("[booster]")
	if !ok || slot < lo || slot > hi {
		return empty, nil, fmt.Errorf("invalid held booster slot")
	}
	var job string
	if box.ID == 490709028 {
		if count != 1 {
			return empty, nil, fmt.Errorf("limited outfit box opens one at a time")
		}
		var e error
		job, e = tickets.SelectionProfessionJob(role.Profession)
		if e != nil {
			return empty, nil, e
		}
	}
	groups, e := heldBoosterGroups(box, job)
	if e != nil {
		return empty, nil, e
	}
	if box.ID != 10417785 {
		return openStackableGroups(store, role, slot, count, tickets, box, groups, permits...)
	}
	if count != 1 {
		return empty, nil, fmt.Errorf("oath box opens one at a time")
	}
	candidates := make([]characters.BoosterReward, 0, 12)
	for _, r := range groups[0] {
		rule, e := tickets.EquipmentRule(r.Template)
		if e != nil || rule.Type != "[oath]" || rule.MinimumLevel != 115 || rule.Rarity != 3 {
			return empty, nil, fmt.Errorf("invalid oath reward source %d", r.Template)
		}
		def, e := tickets.EquipmentScript(r.Template)
		if e != nil || !strings.HasPrefix(def.Path, "equipment/character/common/oath/") || len(catalog.SectionTokens(def, "[durability]")) != 0 {
			return empty, nil, fmt.Errorf("unexpected oath reward attributes")
		}
		candidates = append(candidates, characters.BoosterReward{Template: r.Template, Count: 1})
	}
	alt, e := storeBoosterReward(tickets, box.ID, catalog.BoosterEntry{Template: 10419540, Weight: 1000, Count: 1})
	if e != nil {
		return empty, nil, e
	}
	return store.UseOathBooster567(context.Background(), role.ID, slot, candidates, alt)
}
