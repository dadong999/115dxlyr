package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/gamewire"
)

func TestDnlCraftMaterialRecipeIntoMaterialBag(t *testing.T) {
	env, sent := newDnlEnv(t, 8201)
	ctx := context.Background()
	env.itemInfo = stubDnlItems("[material expert job]")
	var rec catalog.DnlRecipe
	for _, r := range catalog.DnlRecipes() {
		if r.Category == 1 && len(r.Materials) > 0 && len(r.Results) > 0 {
			rec = r
			break
		}
	}
	if rec.No == 0 {
		t.Fatal("no category=1 recipe in catalog")
	}
	for _, mat := range rec.Materials {
		if _, err := env.store.DnlMaterialBagAdd(ctx, mat.Item, mat.Count); err != nil {
			t.Fatal(err)
		}
	}
	env.op = 1924
	env.raw = make([]byte, 21)
	body := make([]byte, 8)
	binary.LittleEndian.PutUint32(body[0:4], rec.No)
	binary.LittleEndian.PutUint32(body[4:8], 1)
	env.plain = body
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1924)
	if !ok || len(ack.body) != 9 || ack.body[0] != 1 {
		t.Fatalf("craft ack=%+v", *sent)
	}
	if got := binary.LittleEndian.Uint32(ack.body[1:5]); got != rec.No {
		t.Fatalf("ack recipe=%d want %d", got, rec.No)
	}
	bag, _ := env.store.DnlMaterialBag(ctx)
	for _, mat := range rec.Materials {
		if bag[mat.Item] != 0 {
			t.Fatalf("material %d not consumed: %d", mat.Item, bag[mat.Item])
		}
	}
	res := rec.Results[0]
	if bag[res.Item] < res.Count {
		t.Fatalf("result %d missing from material bag: %d (bag=%v)", res.Item, bag[res.Item], bag)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlMaterialBag); !ok {
		t.Fatalf("craft must push 2086: %+v", *sent)
	}
}

func TestDnlCraftConsumableRecipeIntoOrdinaryBag(t *testing.T) {
	env, sent := newDnlEnv(t, 8202)
	ctx := context.Background()
	env.itemInfo = stubDnlItems("[booster]")
	var rec catalog.DnlRecipe
	for _, r := range catalog.DnlRecipes() {
		if r.Category == 0 && len(r.Materials) > 0 && len(r.Results) > 0 {
			rec = r
			break
		}
	}
	if rec.No == 0 {
		t.Fatal("no category=0 recipe in catalog")
	}
	// 材料放在普通背包里(space=0),验证"先扣材料袋、再扣普通背包"的合并口径。
	for _, mat := range rec.Materials {
		origin := fmt.Sprintf("test-mat:%d:%d", rec.No, mat.Item)
		if _, err := env.store.GrantBagItem(ctx, 8202, origin, mat.Item, mat.Count, 0, "[booster]"); err != nil {
			t.Fatal(err)
		}
	}
	env.op = 1924
	env.raw = make([]byte, 21)
	body := make([]byte, 8)
	binary.LittleEndian.PutUint32(body[0:4], rec.No)
	binary.LittleEndian.PutUint32(body[4:8], 1)
	env.plain = body
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1924)
	if !ok || ack.body[0] != 1 {
		t.Fatalf("craft ack=%+v", *sent)
	}
	items, err := env.store.Items(ctx, 8202)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range items {
		if it.Template == rec.Results[0].Item && it.Quantity >= rec.Results[0].Count {
			found = true
		}
	}
	if !found {
		t.Fatalf("crafted consumable %d not in ordinary bag: %+v", rec.Results[0].Item, items)
	}
}

func TestDnlCraftRejectsUnknownRecipeAndLack(t *testing.T) {
	env, sent := newDnlEnv(t, 8203)
	env.itemInfo = stubDnlItems("[booster]")
	env.op = 1924
	env.raw = make([]byte, 21)
	body := make([]byte, 8)
	binary.LittleEndian.PutUint32(body[0:4], 999999)
	binary.LittleEndian.PutUint32(body[4:8], 1)
	env.plain = body
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1924)
	if !ok || len(ack.body) != 1 || ack.body[0] != 0 {
		t.Fatalf("unknown recipe ack=%+v", *sent)
	}
	// 材料不足:ack 0 + 推材料袋。
	var rec catalog.DnlRecipe
	for _, r := range catalog.DnlRecipes() {
		if len(r.Materials) > 0 {
			rec = r
			break
		}
	}
	*sent = nil
	binary.LittleEndian.PutUint32(body[0:4], rec.No)
	env.plain = body
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, _ = findDnlPacket(*sent, 1, 1924)
	if ack.body[0] != 0 {
		t.Fatalf("lack material must ack 0, got %x", ack.body)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlMaterialBag); !ok {
		t.Fatalf("lack material must push 2086")
	}
}

func TestDnlSellMaterialAddsSeal(t *testing.T) {
	env, sent := newDnlEnv(t, 8204)
	ctx := context.Background()
	const item = 10332537 // 扳手,单价 4
	if _, err := env.store.GrantBagItem(ctx, 8204, "test-sell", item, 2, 0, "[material expert job]"); err != nil {
		t.Fatal(err)
	}
	items, err := env.store.Items(ctx, 8204)
	if err != nil {
		t.Fatal(err)
	}
	var slot uint16
	for _, it := range items {
		if it.Template == item {
			slot = it.Slot
		}
	}
	before, _ := env.store.DnlSealBalance(ctx, 8204)
	env.op = 1926
	env.raw = make([]byte, 25)
	body := make([]byte, 12)
	binary.LittleEndian.PutUint32(body[0:4], 0x1234)
	binary.LittleEndian.PutUint32(body[4:8], uint32(slot))
	binary.LittleEndian.PutUint32(body[8:12], 1)
	env.plain = body
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1926)
	if !ok || len(ack.body) != 13 || ack.body[0] != 1 {
		t.Fatalf("sell ack=%+v", *sent)
	}
	if binary.LittleEndian.Uint32(ack.body[1:5]) != 0x1234 || binary.LittleEndian.Uint32(ack.body[5:9]) != uint32(slot) {
		t.Fatalf("sell ack echo wrong: %x", ack.body)
	}
	after, _ := env.store.DnlSealBalance(ctx, 8204)
	if after != before+4 {
		t.Fatalf("seal=%d want %d (+4)", after, before+4)
	}
	if seal, ok := findDnlPacket(*sent, 0, gamewire.DnlSealBalance); !ok || binary.LittleEndian.Uint32(seal.body) != after {
		t.Fatalf("sell must push 2078 with %d", after)
	}
	items, _ = env.store.Items(ctx, 8204)
	for _, it := range items {
		if it.Template == item && it.Quantity != 1 {
			t.Fatalf("stack left=%d want 1", it.Quantity)
		}
	}
}
