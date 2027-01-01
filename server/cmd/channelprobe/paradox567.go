package main

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/channel"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/world"
	"fmt"
	"time"
)

func addParadoxChannel567(base channel.Config, r *localRaidChannels) error {
	if r == nil || r.table == nil || base.LocalChannelRows()[118] == 0 {
		return fmt.Errorf("actual msg10 lacks Paradox channel")
	}
	room, ok := r.table.Rooms[118]
	ad, yes := r.table.Admissions[118]
	if !ok || !yes || room.Town != 238 || room.Area != 0 || ad.MinimumLevel == nil || *ad.MinimumLevel != 115 {
		return fmt.Errorf("invalid paradox channel source")
	}
	if !r.enabled(world.ParadoxChannel567) {
		r.types = append(r.types, world.ParadoxChannel567)
	}
	return nil
}
func paradoxBoardView567(ctx context.Context, s *characters.Store, r characters.Role, cat catalog.ParadoxCatalog567, server byte, discover *characters.ParadoxDiscover567) (characters.ParadoxBoard567, []entryPacket, error) {
	roles, e := s.List(ctx)
	if e != nil {
		return characters.ParadoxBoard567{}, nil, e
	}
	points := map[int64]uint32{}
	if oathSet567.rules != nil {
		for _, x := range roles {
			items, e := s.Items(ctx, x.ID)
			if e != nil {
				return characters.ParadoxBoard567{}, nil, e
			}
			points[x.ID] = oathSetPoints567(items, x.Level)
		}
	}
	b, e := s.ParadoxBoard567(ctx, r.ID, cat, points, time.Now(), discover)
	if e != nil {
		return b, nil, e
	}
	wire, e := gamewire.ParadoxBoardNotice567(cat, b, 0)
	if e != nil {
		return b, nil, e
	}
	merc, e := gamewire.ParadoxMercenaryNotice567(b, roles, server)
	if e != nil {
		return b, nil, e
	}
	frames := []entryPacket{{"paradox_board", 0, 2839, wire}}
	if discover == nil {
		frames = append(frames, entryPacket{"paradox_relic_empty", 0, 2840, []byte{0, 0, 0, 0, 0, 0, 0, 0, 4}}, entryPacket{"paradox_bookmark_empty", 0, 2845, make([]byte, 12)})
	} else {
		v := make([]byte, 12)
		v[0], v[5], v[6] = 1, discover.Area, discover.Cell
		frames = append(frames, entryPacket{"paradox_discovery", 0, 2845, v})
	}
	// Hunting uses its own daily allowance; retain the native 50-region board.
	hunt, e := s.ParadoxState(ctx, r.ID, time.Now())
	if e != nil {
		return b, nil, e
	}
	frames = append(frames, entryPacket{"paradox_hunt_quota", 0, 2842, gamewire.ParadoxHuntInfo(paradoxQuota(hunt))}, entryPacket{"paradox_mercenary", 0, 2846, merc}, entryPacket{"paradox_bound_empty", 0, 2841, gamewire.ParadoxMercenaryEmptyBound567()})
	return b, frames, nil
}
