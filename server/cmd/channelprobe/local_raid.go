package main

import (
	"context"
	"fmt"
	"slices"

	"dnflocal/internal/catalog"
	"dnflocal/internal/channel"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
	"dnflocal/internal/world"
)

// These are the audited CN lobby routes, joined from clientchannelinfo,
// enterablespecialchannel and cs_channeldetails. A zero quest means that
// the source explicitly has a level-only admission. Never infer one from a
// missing admission. Secondary channels accept local parties only.
type localRaidRoute struct {
	typ, town           uint32
	level, quest, event int
	raid                byte
}

var localRaidRoutes = []localRaidRoute{
	{82, 152, 110, 21019, 641, 8}, // Bakal
	{45, 57, 95, 8672, 2449, 2},   // Fiend War
	{50, 59, 95, 6224, 414, 3},    // Prey
	{67, 83, 100, 12312, 462, 6},  // Sirocco
	{68, 83, 100, 12312, 462, 6},
	{76, 98, 100, 12422, 482, 7}, // Ozma
	{78, 98, 100, 12422, 482, 7},
	{93, 186, 110, 0, 626, 11},    // Asrahan
	{98, 205, 115, 0, 977, 12},    // Nabel
	{111, 225, 115, 0, 812, 13},   // Inae
	{112, 228, 115, 0, 899, 14},   // Delezie
	{121, 244, 115, 0, 689, 15},   // Michaela
	{81, 146, 110, 13763, 776, 0}, // Ispins
	{84, 160, 110, 21092, 621, 0}, // Dimension Cloister
	{91, 178, 110, 21284, 642, 0}, // Dusky Island
	{96, 198, 110, 22735, 680, 0}, // Forest of Awakening, normal and hard
	{99, 204, 115, 0, 627, 0},     // Venus
	{119, 239, 115, 0, 1007, 0},   // Apocalypse
	{107, 205, 115, 0, 977, 12},   // Nabel secondary
	{120, 228, 115, 0, 899, 14},   // Diregie secondary
	{126, 244, 115, 0, 689, 15},   // Michaela secondary
}

func raidRoute(typ uint32) (localRaidRoute, bool) {
	for _, route := range localRaidRoutes {
		if route.typ == typ {
			return route, true
		}
	}
	return localRaidRoute{}, false
}

func (route localRaidRoute) recruitment(a *pvf.Archive) (catalog.RaidRecruitment, error) {
	// The merged directory ends at 13. The two newer CN channels use
	// separate definitions and do not use the legacy entry ticket list.
	if route.raid == 14 || route.raid == 15 {
		return catalog.RaidRecruitment{Raid: route.raid, Parties: 3, HardParties: 3}, nil
	}
	return catalog.ImportRaidRecruitment(a, route.raid, route.town)
}

type localRaidChannels struct {
	types []uint32
	table *world.ChannelTownTable
	wc    *catalog.WorldCatalog
}

func (r localRaidChannels) enabled(typ uint32) bool {
	return slices.Contains(r.types, typ)
}

// The first CMD36 can simply confirm the landing already sent for this
// channel. It does not request a portal transition or a saved position.
func (r localRaidChannels) arrivalReport(typ uint32, current characters.Position, req gamewire.AreaChange) bool {
	if !r.enabled(typ) || r.table == nil {
		return false
	}
	room, ok := r.table.Rooms[typ]
	if !ok || current.Town != room.Town || req.Town != current.Town || req.Area != current.Area ||
		req.PreviousTown != current.Town || uint32(req.PreviousArea) != current.Area {
		return false
	}
	if req.Flag == 0 {
		return req.Extra == 0 && req.Tail == [2]byte{} && req.X == current.X && req.Y == current.Y
	}
	return req.Flag == 1 && current.Area == room.Area && req.X == room.X && req.Y == room.Y
}

// Enforce the same channel boundary on town changes. In particular, the
// Asrahan waiting room contains a cross-town portal to the Bakal gate.
func (r localRaidChannels) allowTown(typ, town uint32) bool {
	if len(r.types) == 0 || town == ^uint32(0) {
		return true
	}
	if r.enabled(typ) {
		return r.table.Rooms[typ].Town == town
	}
	for _, mapped := range r.types {
		if r.table != nil && r.table.Rooms[mapped].Town == town {
			return false
		}
	}
	for _, route := range localRaidRoutes {
		if route.town == town {
			return false
		}
	}
	return true
}

func (r localRaidChannels) hasRoute(route localRaidRoute, qc *catalog.QuestCatalog) bool {
	room, ok := r.table.Rooms[route.typ]
	if !ok || room.ChannelType != route.typ || room.Town != route.town || room.Area != 0 {
		return false
	}
	rule, ok := r.table.Admissions[route.typ]
	if !ok || rule.ChannelType != route.typ || rule.Town != 0 && rule.Town != room.Town ||
		rule.MinimumLevel == nil || *rule.MinimumLevel != route.level ||
		rule.OpenEvent == nil && route.typ != 119 || rule.OpenEvent != nil && *rule.OpenEvent != route.event {
		return false
	}
	if route.quest == 0 {
		if rule.UnlockQuest != nil {
			return false
		}
	} else {
		if rule.UnlockQuest == nil || *rule.UnlockQuest != route.quest {
			return false
		}
		q, ok := qc.Quests[uint32(route.quest)]
		if !ok || q.ID != uint32(route.quest) || q.Script.Path == "" || q.Kind == "" ||
			q.MinimumLevel > uint32(route.level) || len(q.Pending) != 0 {
			return false
		}
	}
	// The CN gate needs both a valid arrival and a way into its waiting room.
	gate, ok := r.wc.Areas[catalog.AreaKey(room.Town, room.Area)]
	if !ok || !slices.ContainsFunc(gate.Walkable, func(rect [4]int32) bool {
		return world.Contains(rect, room.X, room.Y)
	}) || !slices.ContainsFunc(gate.Portals, func(portal catalog.Portal) bool {
		return portal.Town == room.Town && portal.Area == 1
	}) {
		return false
	}
	for _, id := range []uint32{0, 1} {
		a, ok := r.wc.Areas[catalog.AreaKey(room.Town, id)]
		if !ok || a.Town != room.Town || a.Area != id || len(a.Walkable) == 0 || a.MinimumLevel > uint32(route.level) {
			return false
		}
		if need, err := a.EntryQuest(r.wc.Source.Format); err != nil || need != 0 && int(need) != route.quest {
			return false
		}
	}
	return true
}

// specialLocalChannelTypes 是 C# 特殊频道表里除攻坚/军团/征讨之外,需要在
// 本地目录中给出入口记录的频道类型:交易-拍卖行(3)、五陵(56)、云上长安(69)、
// 梦境之塔(100)、赤红铁矿(106)、竞拍厅(110)、世界领主感染地(113)、
// 悖论迷宫(118)、余烬之抵抗(130)。它们不进入 raids.types(攻坚/军团恢复逻辑
// 不适用),但必须拥有独立端口与目录记录,客户端才能在频道选择里连上。
var specialLocalChannelTypes = []uint32{3, 56, 69, 100, 106, 110, 113, 118, 130}

func withLocalRaids(base channel.Config, table *world.ChannelTownTable, wc *catalog.WorldCatalog, qc *catalog.QuestCatalog, courses ...conquestDirectory) (channel.Config, localRaidChannels, error) {
	if table == nil || wc == nil || qc == nil || len(wc.Source.Checksum) != 64 || wc.Source.Checksum != qc.Source.Checksum {
		return base, localRaidChannels{}, fmt.Errorf("raid channels require matching town and quest catalogs")
	}
	r := localRaidChannels{table: table, wc: wc}
	rows := base.LocalChannelRows()
	events := channelOpenEvents565(base.Script())
	for _, route := range localRaidRoutes {
		if rows[route.typ] != 0 && slices.Contains(events, uint16(route.event)) && r.hasRoute(route, qc) {
			r.types = append(r.types, route.typ)
		}
	}
	for _, d := range courses {
		d.channels(base, &r)
	}
	if len(r.types) == 0 {
		return base, localRaidChannels{}, fmt.Errorf("no supported raid lobby in the active script and catalogs")
	}
	directoryTypes := append([]uint32(nil), r.types...)
	for _, typ := range specialLocalChannelTypes {
		if rows[typ] == 0 || slices.Contains(directoryTypes, typ) {
			continue
		}
		if room, mapped := table.Rooms[typ]; mapped {
			if _, admitted := table.Admissions[typ]; !admitted {
				continue
			}
			if _, ok := wc.Areas[catalog.AreaKey(room.Town, room.Area)]; !ok {
				continue
			}
		}
		// No room mapping (trade / xian_village) is valid: C# leaves the
		// character in the saved town and enters the channel normally.
		directoryTypes = append(directoryTypes, typ)
	}
	config, err := base.WithLocalChannelTypes(directoryTypes...)
	if err != nil {
		return base, localRaidChannels{}, err
	}
	return config, r, nil
}

// landing computes a destination only. Its caller commits the position
// after admission; a failed check never falls back to an ordinary town on a
// connection which already carries the raid channel's identity.
func (r localRaidChannels) landing(ctx context.Context, store *characters.Store, role characters.Role, graduated bool, typ uint32) (characters.Position, error) {
	var zero characters.Position
	if !r.enabled(typ) || store == nil || role.ID <= 0 {
		return zero, fmt.Errorf("raid channel unavailable for role %d", role.ID)
	}
	if !graduated {
		return zero, fmt.Errorf("tutorial_incomplete")
	}
	// Read the effective level and growth from the same local roster that
	// handles character selection. Do not trust a stale higher level.
	list, err := store.List(ctx)
	if err != nil {
		return zero, err
	}
	index := slices.IndexFunc(list, func(v characters.Role) bool { return v.ID == role.ID })
	if index < 0 || list[index].Level != role.Level || list[index].Growth != role.Growth || role.Level < 1 || role.Level > 115 {
		return zero, fmt.Errorf("raid character state has changed")
	}
	source := r.wc.Source.Checksum
	complete, err := store.TutorialCompleted(ctx, role.ID, source)
	if err != nil {
		return zero, err
	}
	if !complete {
		return zero, fmt.Errorf("tutorial_incomplete")
	}
	done := map[uint32]bool{}
	if quest, required := r.table.UnlockQuest(typ); required {
		saved, err := store.Quests(ctx, role.ID, source)
		if err != nil {
			return zero, err
		}
		for _, q := range saved {
			if uint32(q.ID) == quest && q.Status == "completed" && q.Remaining == 0 {
				done[quest] = true
			}
		}
	}
	dest, ok, reason := r.table.ProjectPosition(zero, typ, role.Level, role.Growth, complete, done)
	if !ok {
		return zero, fmt.Errorf("raid channel %d: %s", typ, reason)
	}
	session := world.Session{Catalog: r.wc, Store: store, Role: role, Position: dest}
	if err := session.Validate(dest); err != nil {
		return zero, fmt.Errorf("raid landing: %w", err)
	}
	return dest, nil
}
