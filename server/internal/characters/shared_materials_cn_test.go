package characters

import (
	"errors"
	"testing"

	"dnflocal/internal/catalog"
)

func TestSharedMaterialsCNCrossRoleAndMigration(t *testing.T) {
	s, first := dungeonEntryStore(t, 156)
	ctx := t.Context()
	if err := s.OpenQuests(ctx); err != nil {
		t.Fatal(err)
	}
	create := func(name string) int64 {
		t.Helper()
		r, err := s.Create(ctx, name, 0, make([]byte, 10))
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	second, other := create("Second"), create("Other")
	if _, err := s.db.Exec("UPDATE characters SET account='other' WHERE id=?", other); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO stackable_items VALUES
		(?,121,3037,56222),(?,122,3035,1),(?,123,10100116,9),(?,124,10404330,52),
		(?,136,3037,109),(?,137,3035,3),(?,138,10100116,4),(?,121,3037,123)`,
		first, first, first, first, second, second, second, other); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("INSERT INTO stackable_pickups VALUES('prior',?,136,3037)", second); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.EnableSharedMaterialsCN(ctx); err != nil {
			t.Fatal(err)
		}
	}
	check := func(role int64, expected MaterialBalancesCN) {
		t.Helper()
		b, err := s.SharedMaterialsCN(ctx, role)
		if err != nil || b != expected {
			t.Fatalf("role %d got %+v, want %+v (%v)", role, b, expected, err)
		}
	}
	want := MaterialBalancesCN{2: 4, 4: 56331, 7: 13}
	check(first, want)
	check(second, want)
	check(create("Newbie"), want)
	check(other, MaterialBalancesCN{4: 123})
	var carried, archived, unrelated int
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM stackable_items),
		(SELECT count(*) FROM material_migration_cn),(SELECT quantity FROM stackable_items WHERE character_id=? AND slot=124)`, first).Scan(&carried, &archived, &unrelated); err != nil || carried != 1 || archived != 7 || unrelated != 52 {
		t.Fatal(carried, archived, unrelated, err)
	}
	for _, origin := range []string{"prior", "drop", "drop"} {
		got, err := s.CollectStackableCount(ctx, second, origin, 3037, 3, 1, [2]uint16{121, 121})
		if err != nil || len(got) != 1 || got[0].Slot != 367 {
			t.Fatal(got, err)
		}
	}
	want[4] += 3
	check(first, want)
	if _, err := s.ConsumeStackableCount(ctx, second, 365, 3037, 1); !errors.Is(err, ErrInsufficientStack) {
		t.Fatal(err)
	}
	if _, err := s.ConsumeStackableCount(ctx, second, 136, 3037, 1); err == nil {
		t.Fatal("old bag slot spent after migration")
	}
	if _, err := s.ConsumeStackableCount(ctx, second, 367, 3037, 99999); !errors.Is(err, ErrInsufficientStack) {
		t.Fatal(err)
	}
	check(first, want)
	if _, err := s.ConsumeStackableCount(ctx, first, 367, 3037, 5); err != nil {
		t.Fatal(err)
	}
	want[4] -= 5
	check(second, want)
	costs := []DungeonEntryCost{{Amount: 2, Alternatives: []DungeonEntryMaterial{{Template: 3035}}}}
	for range 2 {
		if _, err := s.ChargeDungeonEntry(ctx, first, "shared", 8, costs); err != nil {
			t.Fatal(err)
		}
	}
	want[2] -= 2
	check(second, want)
	// All-or-nothing payment if a second cost fails.
	request := BuyRequest{Template: 10361516, Quantity: 1}
	price := catalog.QuestMaterial{Template: 10100116, Amount: 13}
	if _, _, err := s.BuyItem(ctx, first, "bad", request, 0, 0, true, 99, 121, 176, price, catalog.QuestMaterial{Template: 3035, Amount: 9}); err == nil {
		t.Fatal("unexpected success")
	}
	check(first, want)
	row, _, err := s.BuyItem(ctx, first, "shop", request, 0, 0, true, 99, 121, 176, price)
	if err != nil || row.Item.Slot != 379 {
		t.Fatal(row, err)
	}
	want[7] = 0
	want[16] = 1
	check(second, want)
	if _, err := s.db.Exec("INSERT INTO stackable_items VALUES(?,136,3037,9)", second); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.ReconcileSharedMaterialsCN(ctx, first); err != nil {
			t.Fatal(err)
		}
	}
	want[4] += 9
	check(second, want)
	check(other, MaterialBalancesCN{4: 123})
}

func TestSharedMaterialsCNDisjointFullBag(t *testing.T) {
	s, role, src := disjointOnceStore(t)
	ctx := t.Context()
	if err := s.EnableSharedMaterialsCN(ctx); err != nil {
		t.Fatal(err)
	}
	for slot := 121; slot <= 176; slot++ {
		if _, err := s.db.Exec("INSERT INTO stackable_items VALUES(?,?,10404330,5)", role, slot); err != nil {
			t.Fatal(err)
		}
	}
	rewards := []DisjointGrant{{3037, 7, 5, "[material]"}, {10361515, 3, 1, "[material]"}, {3037, 4, 5, "[material]"}}
	if _, _, err := s.DisjointEquipmentOnce(ctx, role, "fail", []byte{2}, src, append(rewards, DisjointGrant{4000, 1, 1, "[material]"}), nil); !errors.Is(err, ErrDisjointBagFull) {
		t.Fatal(err)
	}
	if b, err := s.SharedMaterialsCN(ctx, role); err != nil || b != (MaterialBalancesCN{}) {
		t.Fatal(b, err)
	}
	for i := range 2 {
		out, replay, err := s.DisjointEquipmentOnce(ctx, role, "ok", []byte{1}, src, rewards, nil)
		if err != nil || replay != (i == 1) || len(out) != 2 || out[0].Count != 11 || out[0].Item.Slot != 367 || out[1].Item.Slot != 378 {
			t.Fatal(out, replay, err)
		}
	}
	if b, err := s.SharedMaterialsCN(ctx, role); err != nil || b != (MaterialBalancesCN{4: 11, 15: 3}) {
		t.Fatal(b, err)
	}
}

func TestSharedMaterialsCNOverflowRollsBack(t *testing.T) {
	s, role := dungeonEntryStore(t, 156)
	if _, err := s.db.Exec("INSERT INTO stackable_items VALUES(?,121,3037,4294967295),(?,122,3037,1)", role, role); err != nil {
		t.Fatal(err)
	}
	if err := s.EnableSharedMaterialsCN(t.Context()); err == nil {
		t.Fatal("overflow accepted")
	}
	var n, total int64
	if err := s.db.QueryRow("SELECT count(*),sum(quantity) FROM stackable_items").Scan(&n, &total); err != nil || n != 2 || total != 4294967296 {
		t.Fatal(n, total, err)
	}
}

func TestAccountInventorySoulsMigration(t *testing.T) {
	s, first := dungeonEntryStore(t, 156)
	ctx := t.Context()
	if err := s.OpenQuests(ctx); err != nil {
		t.Fatal(err)
	}
	second, err := s.Create(ctx, "Second", 0, make([]byte, 10))
	if err != nil {
		t.Fatal(err)
	}
	// Legacy shared-material rows (space 36) plus a carried bag stack.
	if _, err := s.db.Exec(`INSERT INTO account_materials_cn(account,template,quantity) VALUES('local-stage1',10415190,249),('local-stage1',10415191,69999)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("INSERT INTO stackable_items VALUES(?,126,10415191,13)", first); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.EnableSharedMaterialsCN(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// Shared table is back to the 17 C# entries.
	var slots int
	if err := s.db.QueryRow("SELECT count(*) FROM shared_material_slots_cn").Scan(&slots); err != nil || slots != 17 {
		t.Fatal(slots, err)
	}
	if b, err := s.SharedMaterialsCN(ctx, first); err != nil || b != (MaterialBalancesCN{}) {
		t.Fatalf("souls must leave space 36: %+v %v", b, err)
	}
	if raw, ok, err := s.CompatRead(ctx, first, "x"); ok || err != nil {
		_ = raw
	}
	got, err := s.AccountInventoryCN(ctx, second.ID)
	if err != nil || len(got) != 2 || got[0].Template != 10415190 || got[0].Quantity != 249 || got[1].Template != 10415191 || got[1].Quantity != 70012 {
		t.Fatalf("account inventory %+v %v", got, err)
	}
	var left int
	if err := s.db.QueryRow("SELECT count(*) FROM account_materials_cn WHERE template IN (10415190,10415191)").Scan(&left); err != nil || left != 0 {
		t.Fatal("legacy rows left", left, err)
	}
	item, err := s.CreditAccountInventoryCN(ctx, first, 10415191, 5)
	if err != nil || item.Slot != got[1].Slot || item.Quantity != 70017 {
		t.Fatalf("credit %+v %v", item, err)
	}
}
