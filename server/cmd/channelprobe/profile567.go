package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
)

const activitySource567 = "683e35e41ddadecd1ce84d4cc42d4cfa42f810ddcec2331f1aafca7e6ac7c845"

var cnTime567 = time.FixedZone("CN", 8*3600)

// Special channels receive just the script switch during the weekend.
// Do not send ordinary-town panels or apply another combat modifier here.
func (a *localActivities) special567(channel uint32, existing []uint16, now time.Time) []uint16 {
	d := a.calendar[2787]
	if !a.weekendChannels567[channel] || now.Unix() < int64(d.Start) || now.Unix() > int64(d.End) || slices.Contains(existing, uint16(2787)) {
		return existing
	}
	switch now.In(cnTime567).Add(-6 * time.Hour).Weekday() {
	case time.Saturday, time.Sunday, time.Monday:
		ids := append(slices.Clone(existing), 2787)
		slices.Sort(ids)
		return ids
	}
	return existing
}

// A replacement id has semantics local to this profile. Never rewrite global
// CN channel tables, catalog files, or a character's older activity receipts.
func (a *localActivities) install567(src *pvf.Archive, g *catalog.Gameplay, t *catalog.UpgradeTicketCatalog) error {
	if src == nil || src.Snapshot().Checksum != activitySource567 || a == nil || a.calendar == nil || a.v567 {
		return fmt.Errorf("expected a fresh CN activity plan and the 56.7.15 export")
	}
	tok, err := src.Tokens("list/event.lst")
	if err != nil {
		return err
	}
	rows, err := catalog.ParseIndex(tok)
	if err != nil {
		return err
	}
	idx := map[uint32]string{}
	for _, r := range rows {
		idx[r.ID] = r.Path
	}
	if len(idx) != 235 {
		return fmt.Errorf("unexpected 56.7.15 event index length %d", len(idx))
	}
	// Obsolete quest/NPC entrances (horse defence, sandbag, Calabash game)
	// and the old meaning of 2666 are not carried forward. Attendance is
	// independent of the Calabash game NPC.
	a.ids = slices.DeleteFunc(a.ids, func(id uint16) bool {
		switch id {
		case 510, 877, 2788, 2942, 2666:
			delete(a.calendar, id)
			return true
		}
		return false
	})
	const prefix = "live/event/chn/2026/"
	for _, ev := range []struct {
		id          uint16
		path, title string
		day         int
	}{
		{365, "1224_newyear/dailymissionevent.evt", "迎新年，签到享好礼！", 24},
		{2666, "1210_romeospec/lightspecevent.evt", "罗米奥的同行冒险记录", 10},
		{2787, "1224_weekend/dailyretention.cos", "周末元气加油站", 24},
		{2799, "1224_ascensionchronicleteasing/chn_ascensionchronicleteasingevent.ctp", "登仙录·引途秘卷", 24},
		{2877, "1210_aradchampionship/chn_aradchampionshipevent.ctp", "阿拉德争霸赛", 10},
		{2911, "1224_newyear/countdownevent.evt", "", 24},
	} {
		path := prefix + ev.path
		if idx[uint32(ev.id)] != path {
			return fmt.Errorf("activity %d no longer matches the 56.7.15 index", ev.id)
		}
		window := ""
		if strings.HasSuffix(path, ".ctp") {
			data, err := src.CachedCompiledTable(path)
			if err != nil {
				return err
			}
			if err = validateTable567(ev.id, data); err != nil {
				return err
			}
		} else {
			s, err := catalog.ReadScript(src, path)
			if err != nil {
				return err
			}
			switch ev.id {
			case 365:
				v := catalog.SectionTokens(s, "[chat clear keyword]")
				if len(v) != 1 || v[0].Text != "2027" {
					return fmt.Errorf("unexpected new year keyword")
				}
			case 2666:
				v := catalog.SectionTokens(s, "[ui file]")
				if len(v) != 1 || !strings.Contains(v[0].Text, "RomeoSpec") {
					return fmt.Errorf("unexpected Romeo UI")
				}
			case 2787:
				v := catalog.SectionTokens(s, "[cal xui path]")
				if len(v) != 1 || v[0].Text != "Live/Event/Chn/2026/1224_Weekend/cal.xui" {
					return fmt.Errorf("unexpected weekend calendar")
				}
				window = v[0].Text + "/0/0"
				v = catalog.SectionTokens(s, "[weekend buff index]")
				if len(v) != 1 || v[0].Value != 1543 {
					return fmt.Errorf("unexpected weekend buff")
				}
				a.weekendChannels567 = make(map[uint32]bool)
				for _, ch := range catalog.SectionTokens(s, "[weekend buff channel kind]") {
					if ch.Type != 0 || ch.Value <= 0 || ch.Value > 255 {
						return fmt.Errorf("invalid weekend channel")
					}
					a.weekendChannels567[uint32(ch.Value)] = true
				}
				if len(a.weekendChannels567) != 30 {
					return fmt.Errorf("incomplete weekend channels")
				}
			case 2911:
				v := catalog.SectionTokens(s, "[image pack]")
				if len(v) != 1 || !strings.Contains(v[0].Text, "20270101_OntimeEvent") {
					return fmt.Errorf("unexpected countdown")
				}
			}
		}
		a.ids = append(a.ids, ev.id)
		if ev.title != "" {
			// 06:00 China time, with the last second before the January maintenance.
			start := time.Date(2026, 12, ev.day, 6, 0, 0, 0, cnTime567)
			end := time.Date(2027, 1, 7, 6, 0, 0, 0, start.Location()).Unix() - 1
			a.calendar[ev.id] = gamewire.CalendarEntry565{Title: ev.title, Window: window, Category: 3, Start: uint32(start.Unix()), End: uint32(end)}
		}
	}
	slices.Sort(a.ids)
	a.filterSeason567()
	// Ordinary battle pass (2762 system selector + 2763 pass track). Locally
	// it stays open so the pass window/progress/claims remain usable.
	passStart := uint32(time.Date(2026, 7, 27, 6, 0, 0, 0, cnTime567).Unix())
	passEnd := uint32(time.Date(2027, 12, 31, 23, 59, 59, 0, cnTime567).Unix())
	for _, pe := range []struct {
		id    uint16
		title string
	}{{2762, "战令"}, {2763, "漫沙神祇通行券"}} {
		if !slices.Contains(a.ids, pe.id) {
			a.ids = append(a.ids, pe.id)
		}
		a.calendar[pe.id] = gamewire.CalendarEntry565{Title: pe.title, Category: 3, Start: passStart, End: passEnd}
	}
	slices.Sort(a.ids)
	if _, err := gamewire.CalendarEvents565(a.ids, a.calendar); err != nil {
		return err
	}
	if err := catalog.BindActivities567(src, g, t, a.boxes); err != nil {
		return err
	}
	passes, err := catalog.LoadCharacterPasses567(src)
	if err != nil {
		return err
	}
	a.passes567 = make(map[uint32]*characters.PassPlan567)
	for id, p := range passes {
		if a.passes567[id], err = characters.NewPassPlan567(p, t); err != nil {
			return err
		}
	}
	a.v567 = true
	return nil
}

// Only the local 56.7 calendar is seasonal. Raid gates, permanent shop
// features, Destiny III and Primeval Road town switches are added separately.
// Use the original start (not the extended local end date or the baseline's
// Jan 1 placeholder). December entries use the playable UI dates instead of
// the earlier switch staging dates. Undated entries use their release directory.
func (a *localActivities) filterSeason567() {
	starts := map[uint16]string{
		313: "2026-08-20", 331: "2026-09-01", 365: "2026-12-24", 387: "2026-08-18",
		662: "2026-08-11", 801: "2026-10-22", 878: "2026-11-05", 960: "2026-10-07",
		2532: "2026-08-06", 2666: "2026-12-10", 2719: "2026-10-19", 2721: "2026-09-10",
		2787: "2026-12-24", 2798: "2026-11-23", 2799: "2026-12-24", 2877: "2026-12-10",
		2911: "2026-12-24", 2966: "2026-08-11", 2971: "2026-09-22",
		// Explicit exceptions: both career passes, Wandering Band daily and town.
		802: "2026-05-18", 2698: "2026-05-18", 388: "2026-07-27", 2833: "2026-07-27",
	}
	a.retired567 = map[uint32]bool{510: true, 877: true, 2788: true, 2942: true}
	a.ids = slices.DeleteFunc(a.ids, func(id uint16) bool {
		day := starts[id]
		start, err := time.ParseInLocation("2006-01-02 15:04", day+" 06:00", cnTime567)
		exception := id == 802 || id == 2698 || id == 388 || id == 2833
		if err != nil || day < "2026-08-01" && !exception {
			delete(a.calendar, id)
			a.retired567[uint32(id)] = true
			return true
		}
		if d, ok := a.calendar[id]; ok {
			d.Start = uint32(start.Unix())
			a.calendar[id] = d
		}
		return false
	})
	// Keep earned boxes and receipts available after the calendar closes.
	a.miracle = nil
}

func validateTable567(id uint16, t pvf.CompiledTable) error {
	var a, b, c bool
	stages := id != 2877
	for _, r := range t.Records {
		v := r.Cells
		switch id {
		case 2799:
			switch r.Name {
			case "[type]":
				a = len(v) == 1 && v[0].Text == "Clear Quest"
			case "[condition]":
				b = len(v) == 2 && v[1].Number == 26609
			case "[reward]":
				c = len(v) == 2 && v[0].Number == 490044794 && v[1].Number == 1
			}
		case 2877:
			switch r.Name {
			case "[stage minute]":
				stages = len(v) == 3 && v[0].Number == 45 && v[1].Number == 10 && v[2].Number == 5
			case "[session start time]":
				a = len(v) == 3 && v[0].Number == 1200 && v[1].Number == 1600 && v[2].Number == 2000
			case "[min level]":
				b = len(v) == 1 && v[0].Number == 50
			case "[ticket item]":
				c = len(v) == 1 && v[0].Number == 490044510
			}
		}
	}
	if !a || !b || !c || !stages {
		return fmt.Errorf("activity %d has incompatible 56.7.15 rules", id)
	}
	return nil
}

func isOrb567(id uint32) bool { return id >= 490044469 && id <= 490044471 || id == 490044478 }
func isSelection567(id uint32) bool {
	return isOrb567(id) || isAvatar567(id) || id == 490044728 || id == 490044738 || id == 490044487
}

func openOrb567(store *characters.Store, role characters.Role, p []byte, box catalog.Item, tickets *catalog.UpgradeTicketCatalog) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	if store == nil || tickets == nil || !tickets.Source.PermanentItems || !isOrb567(box.ID) || box.Kind != "[booster selection]" || int32(role.Level) < box.MinimumLevel || len(p) != 16 || binary.LittleEndian.Uint32(p[2:]) != 1 {
		return empty, nil, fmt.Errorf("invalid Romeo orb request")
	}
	slot := binary.LittleEndian.Uint16(p)
	lo, hi, ok := characters.StackableSlotRange(box.Kind)
	if !ok || slot < lo || slot > hi {
		return empty, nil, fmt.Errorf("invalid Romeo orb slot")
	}
	plan, err := parseSingleSelection(box.Source)
	if err != nil || plan.mode != 1 || len(plan.groups) != 1 || plan.groups[0].Group != "[etc]" || len(plan.groups[0].Rows) != 2 {
		return empty, nil, fmt.Errorf("unexpected Romeo orb choices")
	}
	group, indices, err := plan.choices(p)
	if err != nil {
		return empty, nil, err
	}
	row := plan.groups[group].Rows[indices[0]]
	it, ok := tickets.StackableDef(uint32(row[0]))
	if !ok || it.Kind != "[enchant waste]" || row[1] != 1 {
		return empty, nil, fmt.Errorf("invalid orb reward")
	}
	reward, err := storeBoosterReward(tickets, box.ID, catalog.BoosterEntry{Template: it.ID, Count: 1})
	if err != nil {
		return empty, nil, err
	}
	return store.UseBooster(context.Background(), characters.BoosterUse{Role: role.ID, Slot: slot, Template: box.ID, Count: 1, Rewards: []characters.BoosterReward{reward}})
}
