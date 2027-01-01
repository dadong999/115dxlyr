package world

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
)

type Packet struct {
	Name string
	Kind byte
	ID   uint16
	Body []byte
}
type Session struct {
	Catalog  *catalog.WorldCatalog
	Store    *characters.Store
	Role     characters.Role
	Position characters.Position
	// Temporary channels have their own entry room. Keep the character's
	// ordinary town and Seria return anchor intact during the visit.
	Transient        bool
	nightmareArrival nightmareArrival567
}

func (s *Session) savePosition(p characters.Position) error {
	if s.Transient {
		return nil
	}
	return s.Store.SavePosition(context.Background(), s.Role.ID, s.Catalog.Source.Checksum, p)
}

func Contains(r [4]int32, x, y uint16) bool {
	return int64(x) >= int64(r[0]) && int64(y) >= int64(r[1]) && int64(x) <= int64(r[0])+int64(r[2]) && int64(y) <= int64(r[1])+int64(r[3])
}
func (s *Session) Validate(p characters.Position) error {
	return s.validatePosition(p, nil)
}

func (s *Session) validateTransition(origin, target characters.Position) error {
	return s.validatePosition(target, &origin)
}

func (s *Session) validatePosition(p characters.Position, origin *characters.Position) error {
	a, ok := s.Catalog.Areas[catalog.AreaKey(p.Town, p.Area)]
	if !ok {
		return fmt.Errorf("unknown source area")
	}
	// 家园(136/150)对所有角色开放:不受 PVF [permission][need level] 与前置任务限制
	// (源 PVF 家园主图标了 17 级,这里统一放开),仅保留可行走区/入口边界校验。
	if !catalog.IsHomeTown(p.Town) {
		minimum := a.MinimumLevel
		if s.Role.Mode == characters.CharacterModeOdyssey && a.OdysseyEnterLevel != 0 {
			minimum = a.OdysseyEnterLevel
		}
		if uint32(s.Role.Level) < minimum {
			return fmt.Errorf("destination level requires %d", minimum)
		}
		required, err := a.EntryQuest(s.Catalog.Source.Format)
		if err != nil {
			return err
		}
		if required != 0 {
			source := s.Catalog.Source.Checksum
			if s.Store == nil || s.Role.ID <= 0 || len(source) != 64 {
				return fmt.Errorf("missing character or source for destination quest %d", required)
			}
			quests, err := s.Store.Quests(context.Background(), s.Role.ID, source)
			if err != nil {
				return fmt.Errorf("check destination quest %d: %w", required, err)
			}
			if !slices.ContainsFunc(quests, func(q characters.QuestState) bool {
				return q.ID == required && q.Status == "completed"
			}) {
				return fmt.Errorf("destination requires completed quest %d", required)
			}
		}
	}
	for _, r := range a.Walkable {
		if Contains(r, p.X, p.Y) {
			return nil
		}
	}
	if origin == nil {
		return fmt.Errorf("outside source walkable area")
	}
	// Current op36 uses the destination map's reciprocal PVF portal rectangle
	// as its spawn point. Some maps place that rectangle a few pixels outside
	// [virtual movable area] so the entrance animation can move the actor in.
	for _, portal := range a.Portals {
		if portal.Town == origin.Town && portal.Area == origin.Area && Contains(portal.Bounds, p.X, p.Y) {
			return nil
		}
	}
	return fmt.Errorf("outside source walkable area and entry portal")
}
func (s *Session) Placement() []Packet {
	p := s.Position
	return []Packet{{"town_actor_placement", 0, 23, gamewire.UserArea(uint16(s.Role.ID), p.Town, p.Area, p.X, p.Y)}, {"town_area_loaded", 0, 24, gamewire.AreaUsers(uint16(s.Role.ID), p.Town, p.Area, p.X, p.Y)}}
}
func (s *Session) Handle(id uint16, p []byte) ([]Packet, error) {
	next := s.Position
	origin := s.Position
	seriaExit := false
	if id == 35 {
		if len(p) < 7 || len(p) > 16 {
			return nil, fmt.Errorf("invalid position length")
		}
		for _, v := range p[7:] {
			if v != 0 {
				return nil, fmt.Errorf("unknown position tail")
			}
		}
		next.X = binary.LittleEndian.Uint16(p)
		next.Y = binary.LittleEndian.Uint16(p[2:])
	} else if id == 36 {
		r, e := gamewire.DecodeAreaChange(p)
		if e != nil {
			return nil, e
		}
		nightmareArrival := s.consumeNightmareArrival567(r)
		if r.PreviousTown != next.Town || uint32(r.PreviousArea) != next.Area {
			return nil, fmt.Errorf("stale origin area")
		}
		if r.IsSameAreaArrival567() || nightmareArrival {
			// Old C# C36 accepted a legal destination after CanEnter.
			// Here the source/destination are identical, so no portal is
			// traversed. Still require the exact PVF walkable rectangle.
			next.X, next.Y = r.X, r.Y
			// The stage60 client confirms (600,250), 14 pixels above the
			// authored walkable edge/arrival (600,264). Acknowledge the
			// already valid server placement, not the invalid client point.
			if nightmareArrival && origin.X == 600 && origin.Y == 264 && r.X == 600 && r.Y == 250 {
				next = origin
			}
			if e := s.Validate(next); e != nil {
				return nil, fmt.Errorf("same area arrival: %w", e)
			}
			if e := s.savePosition(next); e != nil {
				return nil, e
			}
			s.Position = next
			return append([]Packet{{"town_change_ack", 1, 36, []byte{1}}}, s.Placement()...), nil
		}
		if r.IsCurrentAreaSentinel() {
			// 565 client run33 sent destination 0xFFFFFFFF/0xFFFFFFFF with
			// coordinates inside the source map's walkable area. Only allow the
			// conservative, PVF-checked same-area interpretation: keep the
			// current town/area and verify the requested point is walkable.
			// The broader client-side meaning remains unverified (see 阻塞.md).
			next.Town, next.Area = s.Position.Town, s.Position.Area
			next.X, next.Y = r.X, r.Y
			if e := s.Validate(next); e != nil {
				return nil, fmt.Errorf("565 current-area move: %w", e)
			}
			if e := s.savePosition(next); e != nil {
				return nil, e
			}
			s.Position = next
			return append([]Packet{{"town_change_ack", 1, 36, []byte{1}}}, s.Placement()...), nil
		}
		src := s.Catalog.Areas[catalog.AreaKey(next.Town, next.Area)]
		// Do not skip the exact source quest-conditioned Henton gate. The client
		// unlock animation is refreshed by the successful quest completion.
		if r.Town == 39 && r.Area == 0 && catalog.EarlyStoryGate567(src) {
			if s.Store == nil {
				return nil, fmt.Errorf("missing early story gate state")
			}
			qs, err := s.Store.Quests(context.Background(), s.Role.ID, s.Catalog.Source.Checksum)
			if err != nil {
				return nil, err
			}
			if !slices.ContainsFunc(qs, func(q characters.QuestState) bool { return q.ID == 3156 && q.Status == "completed" }) {
				return nil, fmt.Errorf("destination requires completed quest 3156")
			}
		}

		adjacent := false
		for _, portal := range src.Portals {
			if portal.Town == r.Town && portal.Area == r.Area {
				adjacent = true
			}
		}
		// Current world-map transport is not a walk-through portal. The captured
		// request identifies it with flag/tail 5 and retains the exact source
		// town/area. Destination validity is still checked below from current PVF.
		if r.Town == 8 && origin.Town != 8 {
			// The guild menu sends C36 with no world-map tail. Authorize
			// the captured Seria and ordinary town/dungeon-gate guild menu by live membership instead.
			if s.Store == nil || s.Transient {
				return nil, fmt.Errorf("guild hall requires a town guild member")
			}
			guild, err := s.Store.GuildProfile(context.Background(), "local-stage1", s.Role.ID)
			if err != nil {
				return nil, err
			}
			if guild == nil {
				return nil, fmt.Errorf("guild hall requires guild membership")
			}
			dst := s.Catalog.Areas[catalog.AreaKey(r.Town, r.Area)]
			if (src.SeriaReturnWarp || src.Kind == "[normal]" || src.Kind == "[dungeon gate]") &&
				r.Area == 0 && r.Flag == 5 && r.Extra == 0 && r.Tail == [2]byte{} &&
				dst.MapPath == "map/guildagit_2019/guildagit_inside.map" {
				adjacent = true
			}
		}
		// Captured current client guild hall -> Seria instant-return menu.
		// Its no-tail shape is the inverse of the authored guild entry, not a
		// walk-through portal. Keep exact source/destination and native bounds.
		if origin.Town == 8 && src.Kind == "[normal]" && strings.HasPrefix(src.MapPath, "map/guildagit_2019/") &&
			r.Town == 38 && r.Area == 1 && r.Flag == 5 && r.Extra == 0 && r.Tail == [2]byte{} && !s.Transient && s.Store != nil &&
			s.Catalog.Areas[catalog.AreaKey(r.Town, r.Area)].SeriaReturnWarp {
			adjacent = true
		}
		// The home button is a direct town transfer without an authored portal.
		// validateTransition still verifies the destination area and walkable bounds.
		if !adjacent && !s.Transient && catalog.IsHomeTown(r.Town) && (src.SeriaReturnWarp || src.Kind == "[normal]") {
			adjacent = true
		}
		if !adjacent && r.IsTeleportSelection() {
			adjacent = true
		}
		next.Town, next.Area, next.X, next.Y = r.Town, r.Area, r.X, r.Y
		// The stadium's world-map marker lies just beyond its eastern
		// walkable edge. Correct only this teleport from Seria, before
		// applying the same level, quest and bounds checks as any move.
		if src.SeriaReturnWarp && r.IsTeleportSelection() && next.Town == 63 && next.Area == 0 {
			dst := s.Catalog.Areas[catalog.AreaKey(next.Town, next.Area)]
			if dst.MapPath == "map/town/stadium/stadium_quest.map" {
				best := int64(65)
				for _, w := range dst.Walkable {
					edge := int64(w[0]) + int64(w[2])
					d := int64(r.X) - edge
					if Contains(w, r.X, r.Y) {
						next.X = r.X
						break
					}
					if edge >= 0 && d > 0 && d < best && Contains(w, uint16(edge), r.Y) {
						next.X, best = uint16(edge), d
					}
				}
			}
		}
		if src.SeriaReturnWarp && s.Position.Return != nil && s.Position.Return.Town == r.Town && s.Position.Return.Area == r.Area {
			// 走门离开赛丽亚房间:同 CMD1418,落点取目的区域的固定出口(见 seriaExitLanding),
			// 不用客户端请求里或持久化的任意坐标。
			next = s.seriaExitLanding(*s.Position.Return)
			adjacent = true
		}
		seriaExit = src.SeriaReturnWarp
		if !adjacent {
			return nil, fmt.Errorf("destination absent from source portals")
		}
		if catalog.IsHomeTown(next.Town) {
			// 进入家园:返回锚点指向真正的来源村庄。从赛丽亚旅馆进入时沿用房间
			// 已有的锚点(不要用旅馆/家园覆盖);没有锚点时退回艾尔文防线 38/0。
			if !src.SeriaReturnWarp && !catalog.IsHomeTown(origin.Town) {
				back := origin
				back.Return = nil
				next.Return = &back
			} else if next.Return == nil || catalog.IsHomeTown(next.Return.Town) {
				anchor := characters.Position{Town: 38, Area: 0, X: 1677, Y: 222}
				next.Return = &anchor
			}
		} else if s.Catalog.Areas[catalog.AreaKey(next.Town, next.Area)].SeriaReturnWarp {
			if catalog.IsHomeTown(s.Position.Town) {
				// 从家园返回旅馆时不要把家园记为"上一村庄"(对照 C# PreviousVillageLocation),
				// 保留进入家园前的锚点;缺失时退回艾尔文防线 38/0。
				if next.Return == nil || catalog.IsHomeTown(next.Return.Town) {
					anchor := characters.Position{Town: 38, Area: 0, X: 1677, Y: 222}
					next.Return = &anchor
				}
			} else {
				old := s.Position
				old.Return = nil
				next.Return = &old
			}
		}
	} else {
		return nil, fmt.Errorf("unknown town command")
	}
	var e error
	if id == 36 {
		e = s.validateTransition(origin, next)
		if e != nil && seriaExit {
			// 赛丽亚房间(当前 PVF 只有 38/1 一张,自身没有任何 portal)出门时客户端按世
			// 界地图形态自己挑落点,2026-09-16 v74 实测它挑的点常常落在目的地图可行走区
			// 外并被拒绝(请求 38/0 的 (709,162) 与 (733,145) 各一次),表现就是用户说的
			// "右边传送无法传送回原来的地图,比如艾尔文防线"。这里退回目的区域里指回本房
			// 间的固定出口记录(与 CMD1418 同一条记录),仍然要通过同样的校验才提交。
			candidate := s.seriaExitLanding(next)
			candidate.Return = next.Return
			if candidate.X != next.X || candidate.Y != next.Y {
				if fallback := s.validateTransition(origin, candidate); fallback == nil {
					next, e = candidate, nil
				}
			}
		}
	} else {
		e = s.Validate(next)
	}
	if e != nil {
		return nil, e
	}
	if e := s.savePosition(next); e != nil {
		return nil, e
	}
	s.Position = next
	if id == 36 {
		return append([]Packet{{"town_change_ack", 1, 36, []byte{1}}}, s.Placement()...), nil
	}
	return nil, nil
}
