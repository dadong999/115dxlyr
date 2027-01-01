package main

import (
	"context"
	"encoding/binary"
	"testing"
	"time"

	"dnflocal/internal/gamewire"
)

func TestDnlIsHomeTown(t *testing.T) {
	if !dnlIsHomeTown(136) || !dnlIsHomeTown(150) {
		t.Fatal("136/150 must be home towns")
	}
	if dnlIsHomeTown(38) || dnlIsHomeTown(0) || dnlIsHomeTown(151) {
		t.Fatal("38/0/151 must not be home towns")
	}
	if dnlLoginFallbackPosition.Town != 38 || dnlLoginFallbackPosition.Area != 1 ||
		dnlLoginFallbackPosition.X != 544 || dnlLoginFallbackPosition.Y != 311 {
		t.Fatalf("login fallback=%+v", dnlLoginFallbackPosition)
	}
}

func TestDnlVillageEntrySequence(t *testing.T) {
	env, sent := newDnlEnv(t, 8401)
	ctx := context.Background()
	if err := dnlSendVillageEntry(env); err != nil {
		t.Fatal(err)
	}
	// 与 C# SendVillageEntryCoreAsync 默认掩码(221..224)+ SendDnlTutorialSyncAsync 一致:
	// 2088 → 2078 → 2081 → 2079 → 2086(bagType=1) → 2086(bagType=4) → 2074 → 2075 → 2076 → 2084。
	idx := map[uint16]int{}
	for i, p := range *sent {
		if p.kind == 0 {
			if _, dup := idx[p.id]; !dup {
				idx[p.id] = i
			}
		}
	}
	order := []uint16{
		gamewire.DnlPlayPoint, gamewire.DnlSealBalance, gamewire.DnlOwnTown,
		gamewire.DnlUnlockList, gamewire.DnlMaterialBag, gamewire.DnlNpcListNotify,
		gamewire.DnlNpcSyncNotify, gamewire.DnlDailyMission, gamewire.DnlDailyVisitor,
	}
	for _, id := range order {
		if _, ok := idx[id]; !ok {
			t.Fatalf("missing opcode %d in %+v", id, *sent)
		}
	}
	if idx[gamewire.DnlPlayPoint] != 0 {
		t.Fatalf("2088 must be first, index=%d", idx[gamewire.DnlPlayPoint])
	}
	if idx[gamewire.DnlOwnTown] > idx[gamewire.DnlUnlockList] {
		t.Fatalf("2079 must follow 2081: 2081@%d 2079@%d", idx[gamewire.DnlOwnTown], idx[gamewire.DnlUnlockList])
	}
	if idx[gamewire.DnlMaterialBag] > idx[gamewire.DnlNpcListNotify] || idx[gamewire.DnlNpcListNotify] > idx[gamewire.DnlDailyMission] ||
		idx[gamewire.DnlDailyMission] > idx[gamewire.DnlDailyVisitor] {
		t.Fatalf("dynamic order 2086→2074→2076→2084 broken: %+v", idx)
	}
	// C# 默认掩码不发的包:2082 农田、2077 进家园状态、2086 空袋(type=2/3)。
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlFarmPlots); ok {
		t.Fatal("2082 must not be sent by village entry (C# default mask omits US225)")
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlEntryState); ok {
		t.Fatal("2077 must not be sent by village entry (C# default mask omits US230)")
	}
	pp, _ := findDnlPacket(*sent, 0, gamewire.DnlPlayPoint)
	if len(pp.body) != 4 || binary.LittleEndian.Uint32(pp.body) != 88 {
		t.Fatalf("play point=%x", pp.body)
	}
	seal, _ := findDnlPacket(*sent, 0, gamewire.DnlSealBalance)
	if len(seal.body) != 8 || binary.LittleEndian.Uint32(seal.body) != 171235 || binary.LittleEndian.Uint32(seal.body[4:]) != 0 {
		t.Fatalf("seal=%x", seal.body)
	}
	unlock, _ := findDnlPacket(*sent, 0, gamewire.DnlUnlockList)
	if string(unlock.body) != "\x00\x00\x00" {
		t.Fatalf("initial unlock=%x", unlock.body)
	}
	// 动态两类袋:bagType 1(材料) → 4(种子/渔具)。
	var bagTypes []byte
	for _, p := range *sent {
		if p.kind == 0 && p.id == gamewire.DnlMaterialBag {
			bagTypes = append(bagTypes, byte(binary.LittleEndian.Uint32(p.body[4:8])))
		}
	}
	wantTypes := []byte{1, 4}
	if string(bagTypes) != string(wantTypes) {
		t.Fatalf("bag types=%v want %v", bagTypes, wantTypes)
	}
	// 2081 布局:默认主题(背景 10/天气 9/地面 10),建筑=泉水+三栋预置小屋。
	own, _ := findDnlPacket(*sent, 0, gamewire.DnlOwnTown)
	if got := binary.LittleEndian.Uint32(own.body[8:12]); got != 10 {
		t.Fatalf("bg=%d", got)
	}
	if got := binary.LittleEndian.Uint32(own.body[12:16]); got != 9 {
		t.Fatalf("weather=%d", got)
	}
	if got := binary.LittleEndian.Uint32(own.body[16:20]); got != 10 {
		t.Fatalf("tile=%d", got)
	}
	count := binary.LittleEndian.Uint32(own.body[20:24])
	if count != 4 {
		t.Fatalf("buildings=%d want 4 (landmark + 3 prebuild)", count)
	}
	if typ := binary.LittleEndian.Uint32(own.body[24:28]); typ != 5 {
		t.Fatalf("first building type=%d want landmark 5", typ)
	}
	if x, y := binary.LittleEndian.Uint32(own.body[28:32]), binary.LittleEndian.Uint32(own.body[32:36]); x != 9 || y != 3 {
		t.Fatalf("landmark pos=%d,%d want 9,3", x, y)
	}
	// 2087 无已学配方时不发。
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlLearnedRecipe); ok {
		t.Fatal("2087 must be skipped when no recipe learned")
	}
	_ = ctx
}

func TestDnlOwnTownReflectsThemeAndGather(t *testing.T) {
	env, sent := newDnlEnv(t, 8402)
	ctx := context.Background()
	if err := env.store.DnlSaveTheme(ctx, 8402, 5, 7, 3); err != nil {
		t.Fatal(err)
	}
	wave, err := env.store.DnlNextGatherWave(ctx, time.Now().Unix(), dnlGatherRespawnSeconds)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := env.store.DnlConsumeGatherSlot(ctx, 8402, wave, 0); err != nil || !ok {
		t.Fatalf("consume gather ok=%v err=%v", ok, err)
	}
	if err := env.store.DnlRecordDecoration(ctx, 8402, 10, 25, 30); err != nil {
		t.Fatal(err)
	}
	if err := dnlSendOwnTown(env); err != nil {
		t.Fatal(err)
	}
	own, ok := findDnlPacket(*sent, 0, gamewire.DnlOwnTown)
	if !ok {
		t.Fatal("missing 2081")
	}
	if bg, weather, tile := binary.LittleEndian.Uint32(own.body[8:12]), binary.LittleEndian.Uint32(own.body[12:16]), binary.LittleEndian.Uint32(own.body[16:20]); bg != 5 || weather != 3 || tile != 7 {
		t.Fatalf("theme=%d,%d,%d want bg5/weather3/tile7", bg, weather, tile)
	}
	count := binary.LittleEndian.Uint32(own.body[20:24])
	decoAt := 24 + int(count)*25
	if got := binary.LittleEndian.Uint32(own.body[decoAt : decoAt+4]); got != 1 {
		t.Fatalf("deco count=%d want 1", got)
	}
	if got := binary.LittleEndian.Uint32(own.body[decoAt+4 : decoAt+8]); got != 10 {
		t.Fatalf("deco index=%d want 10", got)
	}
	tailStart := decoAt + 4 + 20
	// 采集 7 项剔除 1 个已采点位(slot 0) -> 6 项,且尾部时间戳为当前波次。
	if got := own.body[tailStart+16]; got != 6 {
		t.Fatalf("gather count=%d want 6", got)
	}
	if got := binary.LittleEndian.Uint32(own.body[tailStart+17+6*3 : tailStart+17+6*3+4]); got != wave {
		t.Fatalf("wave timestamp=%d want %d", got, wave)
	}
}

func TestDnlThemeUnlocksMergesMaterialBagAndLearnedRecipes(t *testing.T) {
	env, sent := newDnlEnv(t, 8403)
	ctx := context.Background()
	// 材料袋里持有地面 2(10326105)、背景 1(10326115)、天气特效 1(10326201)。
	for _, item := range []uint32{10326105, 10326115, 10326201} {
		if _, err := env.store.DnlMaterialBagAdd(ctx, item, 1); err != nil {
			t.Fatal(err)
		}
	}
	tiles, bgs, effects, err := env.store.DnlThemeUnlocks(ctx, 8403)
	if err != nil {
		t.Fatal(err)
	}
	if string(tiles) != "\x02" || string(bgs) != "\x01" || string(effects) != "\x01" {
		t.Fatalf("unlocks tiles=%v bg=%v eff=%v", tiles, bgs, effects)
	}
	body := gamewire.DnlUnlockBody(tiles, bgs, effects)
	if string(body) != "\x01\x02\x01\x01\x01\x01" {
		t.Fatalf("2079 body=%x", body)
	}
	// 重复调用保持幂等(已持久化到 dnl_theme_owned)。
	if t2, b2, e2, err := env.store.DnlThemeUnlocks(ctx, 8403); err != nil || string(t2) != "\x02" || string(b2) != "\x01" || string(e2) != "\x01" {
		t.Fatalf("second read tiles=%v bg=%v eff=%v err=%v", t2, b2, e2, err)
	}
	_ = sent
}
