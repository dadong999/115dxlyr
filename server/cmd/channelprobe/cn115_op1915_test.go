package main

import (
	"testing"

	"dnflocal/internal/catalog"
)

func TestDnlGatherValidNodesOnly(t *testing.T) {
	env, sent := newDnlEnv(t, 8802)
	env.op = 1915
	env.raw = make([]byte, 21)
	env.plain = make([]byte, 8)
	ctx := t.Context()
	gather := func(slot, count byte) {
		t.Helper()
		*sent = nil
		env.plain[0] = slot
		if err := dnlGather(env); err != nil {
			t.Fatal(err)
		}
		ack, ok := findDnlPacket(*sent, 1, 1915)
		if !ok || len(ack.body) != 4 || ack.body[3] != count {
			t.Fatalf("slot %d count %d: ack=%+v", slot, count, ack)
		}
	}
	gather(2, 0) // reward table entry without a matching node on the map
	gather(255, 0)
	if bag, err := env.store.DnlMaterialBag(ctx); err != nil || len(bag) != 0 {
		t.Fatalf("unknown slots gave rewards: %v %v", bag, err)
	}
	item := dnlGatherRewardItemIDs[0]
	limit := catalog.DnlMaterialMaxStack(item)
	if _, err := env.store.DnlMaterialBagAdd(ctx, item, limit); err != nil {
		t.Fatal(err)
	}
	gather(0, 0)
	if _, err := env.store.DnlMaterialBagRemove(ctx, item, 1); err != nil {
		t.Fatal(err)
	}
	gather(0, 1) // the previous failed credit must not have consumed the node
	if _, err := env.store.DnlMaterialBagRemove(ctx, item, 1); err != nil {
		t.Fatal(err)
	}
	env.plain[1]++
	gather(0, 0) // changing only the client tag must not grant again
	if bag, err := env.store.DnlMaterialBag(ctx); err != nil || bag[item] != limit-1 {
		t.Fatalf("bad final balance: %v %v", bag, err)
	}
}
