package main

import (
	"context"
	"encoding/binary"
	"testing"

	"dnflocal/internal/gamewire"
)

func dnlBuildRequest(op uint32, cat byte, fields [10]uint32) []byte {
	body := make([]byte, 45)
	binary.LittleEndian.PutUint32(body[0:4], op)
	body[4] = cat
	for i := 0; i < 10; i++ {
		binary.LittleEndian.PutUint32(body[5+i*4:9+i*4], fields[i])
	}
	return body
}

func TestDnlBuildThemeSwitch(t *testing.T) {
	env, sent := newDnlEnv(t, 8301)
	ctx := context.Background()
	env.op = 1922
	env.raw = make([]byte, 13+45)
	var f [10]uint32
	f[0], f[1], f[2] = 5, 3, 7
	env.plain = dnlBuildRequest(2, 1, f)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1922)
	if !ok || ack.body[0] != 1 || len(ack.body) != 1+45 {
		t.Fatalf("theme ack=%+v", *sent)
	}
	bg, tile, weather, err := env.store.DnlTheme(ctx, 8301)
	if err != nil || bg != 5 || tile != 7 || weather != 3 {
		t.Fatalf("theme=%d,%d,%d err=%v want 5,7,3", bg, tile, weather, err)
	}
	// 65535 = 不改。
	*sent = nil
	var keep [10]uint32
	keep[0], keep[1], keep[2] = 65535, 65535, 65535
	env.plain = dnlBuildRequest(2, 1, keep)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	if bg, tile, weather, _ = env.store.DnlTheme(ctx, 8301); bg != 5 || tile != 7 || weather != 3 {
		t.Fatalf("theme changed on 65535: %d,%d,%d", bg, tile, weather)
	}
}

func TestDnlBuildPlaceBuildingPrebuildAndMove(t *testing.T) {
	env, sent := newDnlEnv(t, 8302)
	ctx := context.Background()
	env.op = 1922
	env.raw = make([]byte, 13+45)

	// 新建农场 type=2 @ (4,6)。
	var place [10]uint32
	place[3], place[4], place[5] = 2, 4, 6
	env.plain = dnlBuildRequest(1, 2, place)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1922)
	if !ok || ack.body[0] != 1 {
		t.Fatalf("place ack=%+v", *sent)
	}
	buildings, err := env.store.DnlUserBuildings(ctx, 8302)
	if err != nil || len(buildings) != 1 || buildings[0].Type != 2 || buildings[0].X != 4 || buildings[0].Y != 6 || buildings[0].Level != 1 {
		t.Fatalf("buildings=%+v err=%v", buildings, err)
	}

	// 预置小屋:64 字节 ACK 且回显 op 改为 0。
	*sent = nil
	var cottage [10]uint32
	cottage[3], cottage[4], cottage[5] = 6, 10, 0
	env.plain = dnlBuildRequest(1, 2, cottage)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok = findDnlPacket(*sent, 1, 1922)
	if !ok || len(ack.body) != 64 || ack.body[0] != 1 {
		t.Fatalf("prebuild ack len=%d", len(ack.body))
	}
	if op := binary.LittleEndian.Uint32(ack.body[1:5]); op != 0 {
		t.Fatalf("prebuild ack op=%d want 0", op)
	}

	// 移动农场 (4,6) -> (8,9):类型 2 且原坐标非零,走移动分支(ack[38]=0)。
	*sent = nil
	var move [10]uint32
	move[3], move[4], move[5], move[6], move[7] = 2, 8, 9, 4, 6
	env.plain = dnlBuildRequest(2, 2, move)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok = findDnlPacket(*sent, 1, 1922)
	if !ok || ack.body[0] != 1 || ack.body[38] != 0 {
		t.Fatalf("move ack status=%d flag=%d", ack.body[0], ack.body[38])
	}
	buildings, _ = env.store.DnlUserBuildings(ctx, 8302)
	found := false
	for _, b := range buildings {
		if b.Type == 2 && b.X == 8 && b.Y == 9 {
			found = true
		}
	}
	if !found {
		t.Fatalf("building not moved: %+v", buildings)
	}
}

func TestDnlBuildUpgradeLandmarkCostsSealAndMaterials(t *testing.T) {
	env, sent := newDnlEnv(t, 8303)
	ctx := context.Background()
	env.op = 1922
	env.raw = make([]byte, 13+45)

	// 泉水 Lv1 -> Lv2:消耗表 nextLv=2 印章 0、材料无。
	var up [10]uint32
	up[3] = 5
	env.plain = dnlBuildRequest(2, 2, up)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1922)
	if !ok || ack.body[38] != 1 {
		t.Fatalf("upgrade to 2 failed: %+v", *sent)
	}
	if lv, _ := env.store.DnlTownLevel(ctx, 8303); lv != 2 {
		t.Fatalf("town level=%d want 2", lv)
	}

	// Lv2 -> Lv3:印章 60 + 材料 10332523 x3。先不给材料 → 失败且不扣印章。
	*sent = nil
	env.plain = dnlBuildRequest(2, 2, up)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, _ = findDnlPacket(*sent, 1, 1922)
	if ack.body[38] != 0 {
		t.Fatalf("upgrade without materials should fail")
	}
	if lv, _ := env.store.DnlTownLevel(ctx, 8303); lv != 2 {
		t.Fatalf("town level changed on failed upgrade: %d", lv)
	}
	// 给够材料再升。
	if _, err := env.store.DnlMaterialBagAdd(ctx, 10332523, 3); err != nil {
		t.Fatal(err)
	}
	before, _ := env.store.DnlSealBalance(ctx, 8303)
	*sent = nil
	env.plain = dnlBuildRequest(2, 2, up)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, _ = findDnlPacket(*sent, 1, 1922)
	if ack.body[38] != 1 {
		t.Fatalf("upgrade with materials failed: %+v", *sent)
	}
	if lv, _ := env.store.DnlTownLevel(ctx, 8303); lv != 3 {
		t.Fatalf("town level=%d want 3", lv)
	}
	bag, _ := env.store.DnlMaterialBag(ctx)
	if bag[10332523] != 0 {
		t.Fatalf("materials not consumed: %v", bag)
	}
	if after, _ := env.store.DnlSealBalance(ctx, 8303); after != before-60 {
		t.Fatalf("seal=%d want %d", after, before-60)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlSealBalance); !ok {
		t.Fatalf("successful upgrade must push 2078: %+v", *sent)
	}
}

func TestDnlBuildDecorationPlaceMoveRemoveRefund(t *testing.T) {
	env, sent := newDnlEnv(t, 8304)
	ctx := context.Background()
	env.itemInfo = stubDnlItems("[material expert job]")
	env.op = 1922
	env.raw = make([]byte, 13+45)
	const decoItem = 10333323 // objectIndex 1 的建造道具
	if _, err := env.store.DnlMaterialBagAdd(ctx, decoItem, 1); err != nil {
		t.Fatal(err)
	}

	// 摆放:扣材料袋道具。
	var place [10]uint32
	place[3], place[4], place[5] = 1, 2, 3
	env.plain = dnlBuildRequest(1, 3, place)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1922)
	if !ok || ack.body[0] != 1 {
		t.Fatalf("deco place ack=%+v", *sent)
	}
	decos, err := env.store.DnlDecorations(ctx, 8304)
	if err != nil || len(decos) != 1 || decos[0].Index != 1 || decos[0].X != 2 || decos[0].Y != 3 {
		t.Fatalf("decos=%+v err=%v", decos, err)
	}
	if bag, _ := env.store.DnlMaterialBag(ctx); bag[decoItem] != 0 {
		t.Fatalf("deco cost not consumed: %v", bag)
	}

	// 移动 (2,3) -> (5,6)。
	*sent = nil
	var move [10]uint32
	move[3], move[4], move[5], move[6], move[7] = 1, 5, 6, 2, 3
	env.plain = dnlBuildRequest(2, 3, move)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, _ = findDnlPacket(*sent, 1, 1922)
	if ack.body[0] != 1 {
		t.Fatalf("deco move failed")
	}
	decos, _ = env.store.DnlDecorations(ctx, 8304)
	if len(decos) != 1 || decos[0].X != 5 || decos[0].Y != 6 {
		t.Fatalf("deco not moved: %+v", decos)
	}

	// 拆除:把建造道具退还到普通背包。
	*sent = nil
	var remove [10]uint32
	remove[4], remove[5] = 5, 6
	env.plain = dnlBuildRequest(3, 3, remove)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, _ = findDnlPacket(*sent, 1, 1922)
	if ack.body[0] != 1 {
		t.Fatalf("deco remove failed")
	}
	if decos, _ = env.store.DnlDecorations(ctx, 8304); len(decos) != 0 {
		t.Fatalf("deco not removed: %+v", decos)
	}
	items, err := env.store.Items(ctx, 8304)
	if err != nil {
		t.Fatal(err)
	}
	refunded := false
	for _, it := range items {
		if it.Template == decoItem && it.Quantity >= 1 {
			refunded = true
		}
	}
	if !refunded {
		t.Fatalf("deco refund missing from bag: %+v", items)
	}
}
