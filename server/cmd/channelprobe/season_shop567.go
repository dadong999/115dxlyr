package main

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
	"fmt"
	"slices"
	"time"
)

const seasonGrouped567 = 490720605

type seasonShop567 struct {
	devil          *catalog.DevilContracts
	items          map[uint32]catalog.Item
	boxes          map[uint32][][]catalog.BoosterEntry
	limits         map[uint32]characters.SeasonQuota567
	selection      map[uint32]singleSelection
	jobs           map[byte]string
	cases          map[uint32][]uint16
	pools          [][]catalog.BoosterEntry
	rates          []catalog.BoosterEntry
	material, cost uint32
}

func loadSeasonShop567(path string, shop *catalog.CeraShop, g *catalog.Gameplay, t *catalog.UpgradeTicketCatalog, starter catalog.Starter, base ...*pvf.Archive) (*seasonShop567, error) {
	a, err := pvf.OpenScriptCache(path)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	if a.Snapshot().Checksum != activitySource567 {
		return nil, fmt.Errorf("wrong source for 56.7 season shop")
	}
	data, err := catalog.ReadScript(a, "etc/(r)cerashop.etc")
	if err != nil {
		return nil, err
	}
	ability, err := catalog.ReadScript(a, "skill/abilitydatas.dat")
	if err != nil {
		return nil, err
	}
	items, avatar, timed, err := t.SeasonItems567(a)
	if err != nil {
		return nil, err
	}
	m := &seasonShop567{items: items, boxes: map[uint32][][]catalog.BoosterEntry{}, limits: map[uint32]characters.SeasonQuota567{}, selection: map[uint32]singleSelection{}, cases: catalog.AbilityCaseOptions(ability), jobs: map[byte]string{}}
	if len(base) > 0 && base[0] != nil {
		m.devil, err = catalog.ImportDevilContracts(base[0], data.Cells)
		if err != nil {
			return nil, err
		}
	}
	for _, p := range starter.Professions {
		m.jobs[p.ID] = p.Job
	}
	for id, item := range items {
		switch item.Kind {
		case "[booster]":
			s := item.Source
			// Last two cells specify a visual template on the five new-year boxes.
			if n := len(s.Cells); n >= 2 && s.Cells[n-2].Text == "[cerashop detail info template]" && s.Cells[n-1].Type == 0 && s.Cells[n-1].Value == 9 {
				s.Cells = s.Cells[:n-2]
			}
			groups, e := catalog.StoreBoosterGroups(s)
			if e != nil {
				return nil, fmt.Errorf("season box %d: %w", id, e)
			}
			for _, group := range groups {
				for _, entry := range group {
					if _, e := m.reward(entry); e != nil {
						return nil, e
					}
				}
			}
			m.boxes[id] = groups
		case "[grouped random box]":
			if id != seasonGrouped567 {
				return nil, fmt.Errorf("unknown season grouped box %d", id)
			}
			if err := m.grouped(item.Source, avatar); err != nil {
				return nil, err
			}
		case "[booster selection]":
			plan, e := m.selector(item.Source, avatar)
			if e != nil {
				return nil, fmt.Errorf("season selector %d: %w", id, e)
			}
			m.selection[id] = plan
		}
	}
	if len(m.boxes) != 15 || len(m.rates) != 5 || len(m.selection) != 86 {
		return nil, fmt.Errorf("incomplete season catalog: %d boxes, %d groups, %d selectors", len(m.boxes), len(m.rates), len(m.selection))
	}
	rows := catalog.SectionTokens(data, "[season package]")
	products := map[uint32]catalog.CeraShopProduct{}
	if len(rows) != 13*11 {
		return nil, fmt.Errorf("invalid season package rows %d", len(rows))
	}
	for i := 0; i < len(rows); i += 11 {
		id, key := uint32(rows[i].Value), uint32(rows[i+1].Value)
		price := rows[i+4].Value
		item := m.items[key]
		if id < 107004 || id > 107016 || products[id].ItemID != 0 || rows[i+2].Value != 0 || rows[i+3].Value != 0 || price <= 0 || !item.Stackable || (!m.hasBox(key) && key != m.material) {
			return nil, fmt.Errorf("invalid season commodity %d item %d", id, key)
		}
		products[id] = catalog.CeraShopProduct{CommodityID: id, ItemID: key, Count: 1, CeraPrice: uint32(price), Section: "[season package]", Kind: item.Kind, Stackable: true, Script: item.Source.Path, StackLimit: item.StackLimit}
	}
	limits := catalog.SectionTokens(data, "[buy restrict item]")
	single := catalog.SectionTokens(data, "[not stackable buy]")
	if len(limits)%5 != 0 {
		return nil, fmt.Errorf("invalid season purchase restrictions")
	}
	for i := 0; i < len(limits); i += 5 {
		id := uint32(limits[i+1].Value)
		if products[id].ItemID == 0 {
			continue
		}
		period, max := limits[i+2].Value, limits[i+3].Value
		if limits[i+4].Value != 1 || max < 1 || period != 0 && period != 101 || !slices.ContainsFunc(single, func(c pvf.Token) bool { return c.Type == 0 && uint32(c.Value) == id }) {
			return nil, fmt.Errorf("unsupported season purchase restriction %d", id)
		}
		window := "total"
		if period == 101 {
			window = "weekly"
		}
		m.limits[id] = characters.SeasonQuota567{Commodity: id, Period: window, Limit: uint32(max)}
	}
	if len(m.limits) != 8 {
		return nil, fmt.Errorf("incomplete season purchase restrictions")
	}
	t.RegisterSeason567(g, items, timed)
	if shop.Products == nil {
		shop.Products = map[uint32]catalog.CeraShopProduct{}
	}
	for id, row := range products {
		shop.Products[id] = row
	}
	return m, nil
}

func (m *seasonShop567) quota(id uint32, now time.Time) *characters.SeasonQuota567 {
	if m == nil {
		return nil
	}
	q, ok := m.limits[id]
	if !ok {
		return nil
	}
	if q.Period == "weekly" {
		// Rule 101 resets on Monday 06:00 in the CN service timezone.
		shifted := now.In(time.FixedZone("CN", 8*3600)).Add(-6 * time.Hour)
		monday := shifted.AddDate(0, 0, -(int(shifted.Weekday())+6)%7)
		q.Period = monday.Format("2006-01-02")
	}
	return &q
}
func (m *seasonShop567) hasBox(id uint32) bool {
	return m != nil && (id == seasonGrouped567 || len(m.boxes[id]) > 0)
}
func (m *seasonShop567) hasSelection(id uint32) bool {
	return m != nil && len(m.selection[id].groups) > 0
}
func (m *seasonShop567) hasAvatarRewards(id uint32) bool { return m != nil && id == seasonGrouped567 }

func (m *seasonShop567) reward(e catalog.BoosterEntry) (characters.BoosterReward, error) {
	item := m.items[e.Template]
	lo, hi, ok := catalog.StackableSlotRange(item.Kind)
	if !item.Stackable || !ok || e.Count == 0 || e.Count > catalog.EffectiveStackLimit(item.StackLimit) {
		return characters.BoosterReward{}, fmt.Errorf("unknown season reward %d x%d", e.Template, e.Count)
	}
	return characters.BoosterReward{Template: e.Template, Count: e.Count, Stackable: true, SlotMin: lo, SlotMax: hi, StackLimit: item.StackLimit}, nil
}

func (m *seasonShop567) open(s *characters.Store, role characters.Role, slot uint16, id, count uint32, permits ...characters.BoosterBatch567) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	if !m.hasBox(id) || slot < 65 || slot > 120 || !boosterBatchAllowed567(id, count, permits) || int32(role.Level) < m.items[id].MinimumLevel {
		return empty, nil, fmt.Errorf("invalid season box request")
	}
	u := characters.BoosterUse{Batch: boosterBatchPermit567(permits), Role: role.ID, Origin: fmt.Sprintf("season567:%d:%d", role.ID, time.Now().UnixNano()), Slot: slot, Template: id, Count: count}
	for _, batchPart := range boosterBatchChunks567(count, permits) {
		for n := uint32(0); n < batchPart; n++ {
			groups := m.boxes[id]
			avatar := false
			if id == seasonGrouped567 {
				cost := uint64(m.cost) * uint64(count)
				if cost > uint64(^uint32(0)) {
					return empty, nil, fmt.Errorf("booster material overflow")
				}
				u.Material, u.MaterialCount = m.material, uint32(cost)
				group, e := rollBooster(m.rates)
				if e != nil {
					return empty, nil, e
				}
				groups = m.pools[group.Template : group.Template+1]
				avatar = group.Template >= 3
			}
			for _, group := range groups {
				entry, e := rollBooster(group)
				if e != nil {
					return empty, nil, e
				}
				if avatar {
					u.Rewards = append(u.Rewards, characters.BoosterReward{Template: entry.Template, Count: 1, Avatar: true})
					continue
				}
				reward, e := m.reward(entry)
				if e != nil {
					return empty, nil, e
				}
				u.Rewards = append(u.Rewards, reward)
			}
		}
	}
	return s.UseBooster(context.Background(), u)
}
