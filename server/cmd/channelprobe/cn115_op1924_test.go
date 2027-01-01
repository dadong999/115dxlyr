package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

func fillRewardPage(t *testing.T, env compatOpEnv, slots int) characters.Item {
	t.Helper()
	var last characters.Item
	for i := range slots {
		item, err := env.store.GrantBagItem(t.Context(), env.role.ID, fmt.Sprintf("filler:%d:%d", env.role.ID, i), uint32(300000000+i), 1, 1, "[booster]")
		if err != nil {
			t.Fatal(err)
		}
		last = item
	}
	return last
}

func rewardCount(t *testing.T, env compatOpEnv, template uint32) uint32 {
	t.Helper()
	items, err := env.store.Items(t.Context(), env.role.ID)
	if err != nil {
		t.Fatal(err)
	}
	var total uint32
	for _, it := range items {
		if it.Template == template && it.Space == 0 {
			total += it.Quantity
		}
	}
	return total
}

func TestDnlCraftRollbackBothBagsAndRetry(t *testing.T) {
	env, sent := newDnlEnv(t, 8205)
	env.itemInfo = stubDnlItems("[booster]")
	recipe, ok := catalog.DnlRecipeByNo(1)
	if !ok || recipe.Category != 0 || len(recipe.Materials) < 2 || len(recipe.Results) != 1 {
		t.Fatal("missing consumable recipe")
	}
	ctx := t.Context()
	ordinary := recipe.Materials[0]
	if _, err := env.store.GrantBagItem(ctx, env.role.ID, "ordinary", ordinary.Item, ordinary.Count*2, 0, "[booster]"); err != nil {
		t.Fatal(err)
	}
	for _, m := range recipe.Materials[1:] {
		if _, err := env.store.DnlMaterialBagAdd(ctx, m.Item, m.Count*2); err != nil {
			t.Fatal(err)
		}
	}
	last := fillRewardPage(t, env, 31)
	env.op, env.raw, env.session, env.seq = 1924, make([]byte, 21), "craft", 5
	env.plain = binary.LittleEndian.AppendUint32(nil, recipe.No)
	env.plain = binary.LittleEndian.AppendUint32(env.plain, 1)
	craft := func() []byte {
		t.Helper()
		*sent = nil
		if handled, err := cn115OpsDispatch(env); !handled || err != nil {
			t.Fatalf("handled=%v error=%v", handled, err)
		}
		p, found := findDnlPacket(*sent, 1, 1924)
		if !found {
			t.Fatal("missing craft response")
		}
		return p.body
	}
	check := func(remaining, products uint32) {
		t.Helper()
		bag, err := env.store.DnlMaterialBag(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range recipe.Materials[1:] {
			if bag[m.Item] != m.Count*remaining {
				t.Fatalf("wrong home material count %d: %v", m.Item, bag)
			}
		}
		if got := rewardCount(t, env, ordinary.Item); got != ordinary.Count*remaining {
			t.Fatalf("ordinary material count %d", got)
		}
		if got := rewardCount(t, env, recipe.Results[0].Item); got != products {
			t.Fatalf("received %d products, want %d", got, products)
		}
	}
	if ack := craft(); !bytes.Equal(ack, []byte{0}) {
		t.Fatalf("full page response %x", ack)
	}
	check(2, 0)
	if _, err := env.store.ConsumeStackableCount(ctx, env.role.ID, last.Slot, last.Template, 1); err != nil {
		t.Fatal(err)
	}
	ack := craft()
	if len(ack) != 9 || ack[0] != 1 {
		t.Fatalf("retry response %x", ack)
	}
	if replay := craft(); !bytes.Equal(replay, ack) {
		t.Fatalf("changed replay %x, want %x", replay, ack)
	}
	check(1, recipe.Results[0].Count+binary.LittleEndian.Uint32(ack[5:]))
}
