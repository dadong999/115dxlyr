package main

import (
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"

	"dnflocal/internal/gamewire"
	"encoding/hex"
	"reflect"
	"testing"
)

func TestDelezieMaterialBox567Actual(t *testing.T) {
	src := heldSelectionTestSource(t)
	child, entry, err := src.tickets.DelezieMaterialBoxRule567()
	if err != nil || child.ID != 10413522 || entry.Count != 16 {
		t.Fatal(child.ID, entry, err)
	}
	box, _ := src.tickets.StackableDef(catalog.DelezieMaterialBox567)
	cost, err := catalog.ShopMaterialCost(box.Source)
	if err != nil || len(cost) != 1 || cost[0].Amount != 400 || cost[0].Template != 10406851 {
		t.Fatal(cost, err)
	}
	s, id, slot := ceraPackageBuyer(t, catalog.DelezieMaterialBox567)
	if _, err = s.GrantBagItem(t.Context(), id, "bulk", catalog.DelezieMaterialBox567, 499, 0, "[booster]"); err != nil {
		t.Fatal(err)
	}
	// Wire actually captured slot108/count100. Fixture may use a different slot.
	raw, _ := hex.DecodeString("6c00640000000000")
	wireSlot, n, err := gamewire.DecodeWeightedBooster(raw)
	if err != nil || wireSlot != 108 || n != 100 {
		t.Fatal(wireSlot, n, err)
	}
	for i := 0; i < 5; i++ {
		key := string(rune('A' + i))
		used, got, e := s.OpenDelezieMaterialBox567(t.Context(), id, src.tickets, slot, n, key)
		if e != nil || used.Quantity != uint32(400-i*100) || len(got) != 100 {
			t.Fatal(i, used, len(got), e)
		}
		for _, g := range got {
			if g.Template != 10413522 || g.Count != 16 {
				t.Fatal(g)
			}
		}
		before, _ := s.Items(t.Context(), id)
		replay, again, e := s.OpenDelezieMaterialBox567(t.Context(), id, src.tickets, slot, n, key)
		after, _ := s.Items(t.Context(), id)
		if e != nil || !reflect.DeepEqual(replay, used) || !reflect.DeepEqual(got, again) || !reflect.DeepEqual(before, after) {
			t.Fatal("replay changed state", e)
		}
		if _, _, e = s.OpenDelezieMaterialBox567(t.Context(), id, src.tickets, slot, 1, key); e == nil {
			t.Fatal("conflicting duplicate accepted")
		}
	}
	if _, _, err = s.OpenDelezieMaterialBox567(t.Context(), id, src.tickets, slot, 1, "empty"); err == nil {
		t.Fatal("empty stack accepted")
	}
	rows, _ := s.Items(t.Context(), id)
	var total uint32
	for _, row := range rows {
		if row.Template == 10413522 {
			total += row.Quantity
		}
		if row.Template == 10406851 || row.Template == catalog.DelezieMaterialBox567 {
			t.Fatal("unexpected material or box", row)
		}
	}
	if total != 8000 {
		t.Fatal(total)
	}

}

func TestDelezieMaterialBoxBatch675567Actual(t *testing.T) {
	src := heldSelectionTestSource(t)
	s, id, slot := ceraPackageBuyer(t, catalog.DelezieMaterialBox567)
	if _, e := s.GrantBagItem(t.Context(), id, "bulk675", catalog.DelezieMaterialBox567, 674, 0, "[booster]"); e != nil {
		t.Fatal(e)
	}
	p := characters.BoosterBatch567{Template: catalog.DelezieMaterialBox567, Total: 675, Limit: 500, Key: "batch675"}
	box, g, e := s.OpenDelezieMaterialBox567(t.Context(), id, src.tickets, slot, 675, "real675", p)
	if e != nil || box.Quantity != 0 {
		t.Fatal(box, g, e)
	}
	var n uint32
	for _, item := range g {
		if item.Template != 10413522 {
			t.Fatal(item)
		}
		n += item.Count
	}
	if n != 10800 {
		t.Fatal(n)
	}
	_, again, ok, e := s.BoosterReplay567(t.Context(), id, p.Key, slot, 675)
	if e != nil || !ok || !reflect.DeepEqual(g, again) {
		t.Fatal(again, ok, e)
	}
	if _, _, e = s.OpenDelezieMaterialBox567(t.Context(), id, src.tickets, slot, 675, "real675", p); e != nil {
		t.Fatal(e)
	}
	rows, e := s.Items(t.Context(), id)
	if e != nil {
		t.Fatal(e)
	}
	n = 0
	for _, item := range rows {
		if item.Template == 10413522 {
			n += item.Quantity
		}
		if item.Template == 10406851 || item.Template == catalog.DelezieMaterialBox567 {
			t.Fatal("unexpected fee or unopened box", item)
		}
	}
	if n != 10800 {
		t.Fatal(n)
	}
}
