package world

import (
	"context"
	"encoding/binary"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

func homeAreaChangeRequest(town, area uint32, x, y uint16, prevTown uint32, prevArea uint16) []byte {
	b := make([]byte, 25)
	binary.LittleEndian.PutUint32(b[0:4], town)
	binary.LittleEndian.PutUint32(b[4:8], area)
	binary.LittleEndian.PutUint16(b[8:10], x)
	binary.LittleEndian.PutUint16(b[10:12], y)
	b[12] = 0 // flag
	binary.LittleEndian.PutUint32(b[13:17], prevTown)
	binary.LittleEndian.PutUint16(b[17:19], prevArea)
	// 19..23 extra = 0, 23..25 tail = 0
	return b
}

func homeTestCatalog() *catalog.WorldCatalog {
	return &catalog.WorldCatalog{Areas: map[string]catalog.WorldArea{
		catalog.AreaKey(38, 0): {
			Town: 38, Area: 0, MinimumLevel: 1, Kind: "[normal]",
			Walkable: [][4]int32{{199, 193, 700, 150}},
			Portals:  []catalog.Portal{{Bounds: [4]int32{622, 196, 0, 0}, Town: 38, Area: 1}},
		},
		catalog.AreaKey(38, 1): {
			Town: 38, Area: 1, MinimumLevel: 1, Kind: "[gate]",
			SeriaReturnWarp: true,
			Walkable:        [][4]int32{{468, 144, 155, 220}},
		},
		catalog.AreaKey(40, 0): {
			Town: 40, Area: 0, MinimumLevel: 1, Kind: "[normal]",
			Walkable: [][4]int32{{100, 100, 400, 400}},
		},
		catalog.AreaKey(136, 0): {
			Town: 136, Area: 0, MinimumLevel: 17, Kind: "[normal]",
			Walkable: [][4]int32{{80, 98, 2595, 470}},
			Portals:  []catalog.Portal{{Bounds: [4]int32{472, 74, 80, 50}, Town: 38, Area: 1}},
		},
		catalog.AreaKey(150, 0): {
			Town: 150, Area: 0, MinimumLevel: 1, Kind: "[normal]",
			Walkable: [][4]int32{{11, 195, 1200, 580}},
		},
	}}
}

func homeTestSession(t *testing.T, start characters.Position, level byte) (*Session, *characters.Store) {
	t.Helper()
	store, err := characters.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err = store.OpenWorld(context.Background()); err != nil {
		t.Fatal(err)
	}
	role, err := store.Create(context.Background(), "Home", 0, make([]byte, 12))
	if err != nil {
		t.Fatal(err)
	}
	role.Level = level
	return &Session{Catalog: homeTestCatalog(), Store: store, Role: role, Position: start}, store
}

func TestHomeTownValidateSkipsSourceLevelRequirement(t *testing.T) {
	session, store := homeTestSession(t, characters.Position{Town: 38, Area: 1, X: 500, Y: 200}, 1)
	defer store.Close()
	if err := session.Validate(characters.Position{Town: 136, Area: 0, X: 200, Y: 150}); err != nil {
		t.Fatalf("level 1 character must pass home town validation: %v", err)
	}
	if err := session.Validate(characters.Position{Town: 150, Area: 0, X: 200, Y: 250}); err != nil {
		t.Fatalf("level 1 character must pass home landmark validation: %v", err)
	}
	// 非家园区域仍按 PVF [need level] 拒绝。
	if err := session.Validate(characters.Position{Town: 136, Area: 1, X: 200, Y: 150}); err == nil {
		t.Fatal("unknown area must still be rejected")
	}
}

func TestHomeTownEntryFromOrdinaryTownAllowedForLowLevel(t *testing.T) {
	anchor := characters.Position{Town: 40, Area: 0, X: 250, Y: 250}
	session, store := homeTestSession(t, characters.Position{Town: 40, Area: 0, X: 250, Y: 250, Return: &anchor}, 1)
	defer store.Close()
	// 40/0 没有指向 136/0 的传送门、136/0 要求 17 级 —— 家园对所有角色开放,仍应进入。
	packets, err := session.Handle(36, homeAreaChangeRequest(136, 0, 200, 150, 40, 0))
	if err != nil {
		t.Fatalf("home entry rejected: %v", err)
	}
	if session.Position.Town != 136 || session.Position.Area != 0 || session.Position.X != 200 || session.Position.Y != 150 {
		t.Fatalf("position=%+v", session.Position)
	}
	if len(packets) != 3 || packets[0].ID != 36 || packets[0].Body[0] != 1 {
		t.Fatalf("packets=%+v", packets)
	}
	if session.Position.Return == nil || session.Position.Return.Town != 40 || session.Position.Return.Area != 0 {
		t.Fatalf("return anchor=%+v want 40/0", session.Position.Return)
	}
	saved, err := store.LoadPosition(context.Background(), session.Role.ID, "", characters.Position{})
	if err != nil || saved.Town != 136 {
		t.Fatalf("saved=%+v err=%v", saved, err)
	}
}

func TestHomeTownEntryFromSeriaKeepsRoomAnchor(t *testing.T) {
	anchor := characters.Position{Town: 38, Area: 0, X: 250, Y: 250}
	session, store := homeTestSession(t, characters.Position{Town: 38, Area: 1, X: 500, Y: 200, Return: &anchor}, 1)
	defer store.Close()
	if _, err := session.Handle(36, homeAreaChangeRequest(136, 0, 200, 150, 38, 1)); err != nil {
		t.Fatalf("home entry from Seria rejected: %v", err)
	}
	if session.Position.Town != 136 {
		t.Fatalf("position=%+v", session.Position)
	}
	// 进入家园后返回锚点应保留赛丽亚旅馆原本指向的普通城镇(38/0),而不是 38/1。
	if session.Position.Return == nil || session.Position.Return.Town != 38 || session.Position.Return.Area != 0 {
		t.Fatalf("return anchor=%+v want 38/0", session.Position.Return)
	}
}

func TestHomeTownExitToSeriaDoesNotAnchorHomeAsVillage(t *testing.T) {
	anchor := characters.Position{Town: 38, Area: 0, X: 250, Y: 250}
	session, store := homeTestSession(t, characters.Position{Town: 136, Area: 0, X: 200, Y: 150, Return: &anchor}, 1)
	defer store.Close()
	// 家园 136/0 的 PVF 传送门指向 38/1,落点 (544,311) 在 38/1 可行走区内。
	if _, err := session.Handle(36, homeAreaChangeRequest(38, 1, 544, 311, 136, 0)); err != nil {
		t.Fatalf("home exit rejected: %v", err)
	}
	if session.Position.Town != 38 || session.Position.Area != 1 {
		t.Fatalf("position=%+v", session.Position)
	}
	if session.Position.Return == nil || session.Position.Return.Town == 136 {
		t.Fatalf("home must not become previous village, anchor=%+v", session.Position.Return)
	}
	// 从旅馆出门(1418)回到进入家园前的普通城镇 38/0 固定出口 (622,196)。
	packets, err := session.PreviousVillage(nil)
	if err != nil {
		t.Fatalf("previous village rejected: %v", err)
	}
	if session.Position.Town != 38 || session.Position.Area != 0 || session.Position.X != 622 || session.Position.Y != 196 {
		t.Fatalf("landing=%+v want 38/0 (622,196)", session.Position)
	}
	if len(packets) != 2 || packets[0].ID != 23 || packets[1].ID != 24 {
		t.Fatalf("packets=%+v", packets)
	}
}

func TestHomeTownTransientSessionCannotEnter(t *testing.T) {
	session, store := homeTestSession(t, characters.Position{Town: 40, Area: 0, X: 250, Y: 250}, 50)
	defer store.Close()
	session.Transient = true
	if _, err := session.Handle(36, homeAreaChangeRequest(136, 0, 200, 150, 40, 0)); err == nil {
		t.Fatal("transient session must not enter home town")
	}
}
