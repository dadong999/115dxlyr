package main

import (
	"context"
	"encoding/binary"
	"testing"

	"dnflocal/internal/gamewire"
)

func TestDnlMoveItemWarehouseToBagAndBack(t *testing.T) {
	env, sent := newDnlEnv(t, 8101)
	ctx := context.Background()
	env.itemInfo = stubDnlItems("[material expert job]")
	env.event = func(m map[string]any) { t.Logf("event: %v", m) }
	if _, err := env.store.DnlMaterialBagAdd(ctx, 10332537, 3); err != nil {
		t.Fatal(err)
	}
	env.op = 1910
	env.raw = make([]byte, 25)
	plain := make([]byte, 10)
	plain[0] = 2 // 仓库 -> 背包
	binary.LittleEndian.PutUint32(plain[1:5], 10332537)
	binary.LittleEndian.PutUint32(plain[5:9], 2)
	plain[9] = 65
	env.plain = plain
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1910)
	if !ok || len(ack.body) != 1 || ack.body[0] != 1 {
		t.Fatalf("move ack=%+v want [1]", *sent)
	}
	bag, _ := env.store.DnlMaterialBag(ctx)
	if bag[10332537] != 1 {
		t.Fatalf("material bag left=%d want 1", bag[10332537])
	}
	items, err := env.store.Items(ctx, 8101)
	if err != nil {
		t.Fatal(err)
	}
	var slot uint16
	var qty uint32
	for _, it := range items {
		if it.Template == 10332537 {
			slot, qty = it.Slot, it.Quantity
		}
	}
	if qty != 2 {
		t.Fatalf("bag quantity=%d want 2 (items=%+v)", qty, items)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlMaterialBag); !ok {
		t.Fatalf("move must push 2086: %+v", *sent)
	}
	// mode=1 背包 -> 仓库(只允许家园物品段)。
	*sent = nil
	back := make([]byte, 10)
	back[0] = 1
	binary.LittleEndian.PutUint32(back[1:5], uint32(slot))
	binary.LittleEndian.PutUint32(back[5:9], 1)
	back[9] = 0
	env.plain = back
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok = findDnlPacket(*sent, 1, 1910)
	if !ok || ack.body[0] != 1 {
		t.Fatalf("move back ack=%+v", *sent)
	}
	bag, _ = env.store.DnlMaterialBag(ctx)
	if bag[10332537] != 2 {
		t.Fatalf("material bag after move back=%d want 2", bag[10332537])
	}
	if _, ok := findDnlPacket(*sent, 0, 13); !ok {
		t.Fatalf("mode=1 success must push bag snapshot: %+v", *sent)
	}
}

func TestDnlFishCastAndReel(t *testing.T) {
	env, sent := newDnlEnv(t, 8102)
	ctx := context.Background()
	const bait, rod = 10332644, 10332639
	if _, err := env.store.DnlBag4Add(ctx, 8102, bait, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.DnlBag4Add(ctx, 8102, rod, 1); err != nil {
		t.Fatal(err)
	}
	env.op = 1927
	env.raw = make([]byte, 21)
	body := make([]byte, 24)
	binary.LittleEndian.PutUint32(body[0:4], 1)
	binary.LittleEndian.PutUint32(body[4:8], 1)
	binary.LittleEndian.PutUint32(body[8:12], bait)
	binary.LittleEndian.PutUint32(body[12:16], 0)
	binary.LittleEndian.PutUint32(body[16:20], rod)
	binary.LittleEndian.PutUint32(body[20:24], 1) // mode5=1 抛竿
	env.plain = body
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1927)
	if !ok || ack.body[0] != 1 || len(ack.body) != 17 {
		t.Fatalf("cast ack=%+v", *sent)
	}
	fish := binary.LittleEndian.Uint32(ack.body[13:17])
	if fish < 10332595 || fish > 10332610 {
		t.Fatalf("target fish=%d out of range", fish)
	}
	if have, _ := env.store.DnlBag4Count(ctx, 8102, bait); have != 0 {
		t.Fatalf("bait not consumed: %d", have)
	}
	if have, _ := env.store.DnlBag4Count(ctx, 8102, rod); have != 0 {
		t.Fatalf("rod not consumed: %d", have)
	}
	// 收竿成功:回 21 字节结算页,鱼入材料袋。
	*sent = nil
	reel := make([]byte, 24)
	binary.LittleEndian.PutUint32(reel[0:4], 1)
	binary.LittleEndian.PutUint32(reel[4:8], 1)
	binary.LittleEndian.PutUint32(reel[8:12], 1) // action=1 手动收竿
	binary.LittleEndian.PutUint32(reel[12:16], 0)
	binary.LittleEndian.PutUint32(reel[16:20], 0)
	binary.LittleEndian.PutUint32(reel[20:24], 2) // mode5=2
	env.plain = reel
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	result, ok := findDnlPacket(*sent, 1, 1927)
	if !ok || len(result.body) != 21 || result.body[0] != 1 {
		t.Fatalf("reel result=%+v", *sent)
	}
	if got := binary.LittleEndian.Uint32(result.body[13:17]); got != fish {
		t.Fatalf("reel fish=%d want %d", got, fish)
	}
	if length := binary.LittleEndian.Uint32(result.body[17:21]); length < 28 || length > 94 {
		t.Fatalf("fish length=%d out of 28..94", length)
	}
	bag, _ := env.store.DnlMaterialBag(ctx)
	if bag[fish] < 1 {
		t.Fatalf("fish missing from material bag: %v", bag)
	}
	// 鱼饵/鱼钩已耗尽:再次抛竿回 status=0 且不扣任何东西。
	*sent = nil
	env.plain = body
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	deny, ok := findDnlPacket(*sent, 1, 1927)
	if !ok || deny.body[0] != 0 || len(deny.body) != 17 {
		t.Fatalf("cast without material ack=%+v", *sent)
	}
	if binary.LittleEndian.Uint32(deny.body[13:17]) != 0 {
		t.Fatalf("deny ack v3 must be 0: %x", deny.body)
	}
}
