package main

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/world"
	"encoding/binary"
	"fmt"
	"time"
)

// Native N365 1454f33a0: action 4 or 5, count 1, actor u16,
// cosmetic u32. Action 5 invokes the selected SKN's two end animations.
func townTeleportEffect567(actor uint16, cosmetic uint32, depart bool) entryPacket {
	b := make([]byte, 16)
	b[0], b[1] = 5, 1
	name := "town_teleport_arrive"
	if depart {
		b[0] = 4
		name = "town_teleport_depart"
	}
	binary.LittleEndian.PutUint16(b[2:], actor)
	binary.LittleEndian.PutUint32(b[4:], cosmetic)
	return entryPacket{name, 0, 365, b}
}

func townTeleportCooldown567(seconds uint32) entryPacket {
	b := make([]byte, 8)
	b[0], b[1] = 1, 3
	binary.LittleEndian.PutUint32(b[2:], seconds)
	return entryPacket{"town_teleport_cooldown", 0, 364, b}
}

// Resolve the actual selected category 8 skin using the existing role-specific
// ownership projection, including its authored default. Never borrow another
// character's selection or use the default if the catalog itself is invalid.
func selectedTownTeleportSkin567(store *characters.Store, role int64, cat *catalog.DecorationSkinCatalog567) (uint32, error) {
	if store == nil || role <= 0 || role > 65535 || cat == nil {
		return 0, fmt.Errorf("missing teleport appearance state")
	}
	s, e := store.DecorationSkins567(context.Background(), role, 8, cat)
	if e != nil {
		return 0, e
	}
	if f, ok := cat.Family(s.Selected); !ok || f != 8 || !s.Owns(s.Selected) {
		return 0, fmt.Errorf("invalid selected teleport appearance")
	}
	return s.Selected, nil
}

// The departure state is scoped to the connection and its selected town
// session, not persisted as a fictitious arrival. A repeated C2262 is ACKed
// but cannot restart its visual until this source is left or intent expires.
type townTeleportVisual567 struct {
	role       int64
	town, area uint32
	session    *world.Session
	until      time.Time
}

func (v *townTeleportVisual567) clear() { *v = townTeleportVisual567{} }
func (v *townTeleportVisual567) depart(store *characters.Store, cat *catalog.DecorationSkinCatalog567, role int64, town *world.Session, body []byte, allowed bool, now time.Time) ([]entryPacket, error) {
	if len(body) != 0 || !allowed || town == nil || town.Transient || town.Role.ID != role || role <= 0 || role > 65535 {
		return nil, fmt.Errorf("invalid teleport departure")
	}
	ack := entryPacket{"town_teleport_depart_ack", 1, 2262, []byte{1, 0, 0, 0, 0, 0, 0, 0}}
	if v.session == town && v.role == role && v.town == town.Position.Town && v.area == town.Position.Area && now.Before(v.until) {
		return []entryPacket{ack}, nil
	}
	skin, e := selectedTownTeleportSkin567(store, role, cat)
	if e != nil {
		return nil, e
	}
	*v = townTeleportVisual567{role, town.Position.Town, town.Position.Area, town, now.Add(15 * time.Minute)}
	return []entryPacket{ack, townTeleportEffect567(uint16(role), skin, true)}, nil
}

// Only an accepted C36 marked by the client as a teleport and an actual
// destination transition warrants landing. Ordinary portals, same-area
// confirmations, rejected commands and transient channels are untouched.
// Pass already-authoritative position and existing C36 response packets,
// never mutate selection, inventory, position, or portal authorization here.
func (v *townTeleportVisual567) arrive(store *characters.Store, cat *catalog.DecorationSkinCatalog567, role int64, town *world.Session, priorTown, priorArea uint32, body []byte, packets []world.Packet) ([]entryPacket, error) {
	if town == nil || town.Transient || role <= 0 || role > 65535 || role != town.Role.ID {
		return nil, nil
	}
	moved := priorTown != town.Position.Town || priorArea != town.Position.Area
	if moved {
		v.clear()
	}
	if !moved {
		return nil, nil
	}
	req, e := gamewire.DecodeAreaChange(body)
	if e != nil || !req.IsTeleportSelection() || req.PreviousTown != priorTown || uint32(req.PreviousArea) != priorArea || req.Town != town.Position.Town || req.Area != town.Position.Area {
		return nil, nil
	}
	ack, placement, loaded := false, false, false
	for _, p := range packets {
		ack = ack || (p.Kind == 1 && p.ID == 36 && len(p.Body) == 1 && p.Body[0] == 1)
		placement = placement || (p.Kind == 0 && p.ID == 23)
		loaded = loaded || (p.Kind == 0 && p.ID == 24)
	}
	if !ack || !placement || !loaded {
		return nil, nil
	}
	skin, e := selectedTownTeleportSkin567(store, role, cat)
	if e != nil {
		return nil, e
	}
	return []entryPacket{townTeleportEffect567(uint16(role), skin, false)}, nil
}
