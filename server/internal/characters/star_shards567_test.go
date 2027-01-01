package characters

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStarShardRoleMigrationAndOverflow567(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "roles.db")
	s, err := Open(file)
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(err)
	defer func() { s.Close() }()
	check(s.OpenGameplay(ctx))
	a, err := s.Create(ctx, "first", 0, make([]byte, 10))
	check(err)
	b, err := s.Create(ctx, "second", 0, make([]byte, 10))
	check(err)
	_, err = s.db.ExecContext(ctx, "UPDATE characters SET account='fixture',slot=id")
	check(err)
	_, err = s.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS account_material_native(account TEXT,template INTEGER,quantity INTEGER)")
	check(err)
	id := FirstStarShard567
	_, err = s.db.ExecContext(ctx, "INSERT INTO account_material_native(account,template,quantity) VALUES('fixture',?,999)", id)
	check(err)
	_, err = s.db.ExecContext(ctx, "INSERT INTO stackable_items VALUES(?,121,?,9990),(?,122,?,40),(?,121,?,17),(?,123,10415214,8)", a.ID, id, a.ID, id, b.ID, id, a.ID)
	check(err)
	expect := func(role int64, want uint32) {
		t.Helper()
		out, e := s.StarShardCounts567(ctx, role)
		check(e)
		if out[0] != want {
			t.Fatalf("role %d balance %d want %d", role, out[0], want)
		}
	}
	expect(a.ID, 9999)
	expect(b.ID, 17)
	expect(a.ID, 9999)
	var n int
	check(s.db.QueryRowContext(ctx, "SELECT total FROM star_shards567 WHERE role=? AND template=?", a.ID, id).Scan(&n))
	if n != 10030 {
		t.Fatal("migrated total", n)
	}
	check(s.db.QueryRowContext(ctx, "SELECT count(*) FROM stackable_items WHERE template BETWEEN ? AND ?", id, id+11).Scan(&n))
	if n != 0 {
		t.Fatal("shards remained in bag")
	}
	check(s.db.QueryRowContext(ctx, "SELECT total FROM star_common_shards567 WHERE role=?", a.ID).Scan(&n))
	if n != 8 {
		t.Fatal("common shard migration lost value")
	}
	check(s.db.QueryRowContext(ctx, "SELECT quantity FROM account_material_native WHERE account='fixture' AND template=?", id).Scan(&n))
	if n != 999 {
		t.Fatal("unattributed stock touched")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	check(err)
	check(debitStarShard567(ctx, tx, a.ID, id, 100))
	check(tx.Commit())
	check(s.Close())
	s, err = Open(file)
	check(err)
	expect(a.ID, 9930)
	expect(b.ID, 17)
}

func TestStarShardDisjointAtomicReceipt567(t *testing.T) {
	s, role, sources := disjointOnceStore(t)
	ctx := t.Context()
	id := FirstStarShard567 + 11
	grants := []DisjointGrant{{Template: id, Count: 28, Kind: "[material]"}}
	if _, _, err := s.DisjointEquipmentOnce(ctx, role, "rollback", []byte{3}, sources[:1], append(append([]DisjointGrant{}, grants...), DisjointGrant{}), nil); err == nil {
		t.Fatal("invalid secondary grant must roll back entire transaction")
	}
	got, err := s.StarShardCounts567(ctx, role)
	if err != nil || got[11] != 0 {
		t.Fatal(got, err)
	}
	for i := 0; i < 2; i++ {
		got, replay, err := s.DisjointEquipmentOnce(ctx, role, "same", []byte{8}, sources[:1], grants, nil)
		if err != nil || replay != (i == 1) || len(got) != 0 {
			t.Fatal(got, replay, err)
		}
	}
	got, err = s.StarShardCounts567(ctx, role)
	if err != nil || got[11] != 28 {
		t.Fatal(got, err)
	}
	items, err := s.Items(ctx, role)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if IsStarShard567(it.Template) || it.ID == sources[0].ID {
			t.Fatal(it)
		}
	}
}
func TestStarShardBooster567(t *testing.T) {
	s, role := boosterStore(t)
	ctx := t.Context()
	if _, e := s.db.ExecContext(ctx, "INSERT INTO stackable_items VALUES(?,72,10421377,1)", role); e != nil {
		t.Fatal(e)
	}
	id := FirstStarShard567 + 7
	reward := BoosterReward{Template: id, Count: 28, Stackable: true}
	u := BoosterUse{Role: role, Slot: 72, Template: 10421377, Rewards: []BoosterReward{reward, {}}}
	if _, _, e := s.UseBooster(ctx, u); e == nil {
		t.Fatal("invalid secondary reward did not roll back")
	}
	got, e := s.StarShardCounts567(ctx, role)
	if e != nil || got[7] != 0 {
		t.Fatal(got, e)
	}
	u.Rewards = u.Rewards[:1]
	used, granted, e := s.UseBooster(ctx, u)
	if e != nil || used.Quantity != 0 || len(granted) != 1 || granted[0] != (BoosterGranted{Template: id, Count: 28}) {
		t.Fatal(used, granted, e)
	}
	if _, _, e = s.UseBooster(ctx, u); e == nil {
		t.Fatal("spent jar duplicated")
	}
	got, e = s.StarShardCounts567(ctx, role)
	if e != nil || got[7] != 28 {
		t.Fatal(got, e)
	}
	rows, e := s.Items(ctx, role)
	if e != nil {
		t.Fatal(e)
	}
	for _, it := range rows {
		if IsStarShard567(it.Template) || it.Template == 10421377 {
			t.Fatal(it)
		}
	}
}

func TestCommonStarShardActualMigration567(t *testing.T) {
	src := os.Getenv("DNF_TEST_COMMON_SHARD_SNAPSHOT")
	if src == "" {
		t.Skip("requires current migrated snapshot")
	}
	b, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	f := filepath.Join(t.TempDir(), "roles.sqlite")
	if e = os.WriteFile(f, b, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Open(f)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ctx := t.Context()
	var old uint32
	if e = s.db.QueryRow("SELECT coalesce(sum(quantity),0) FROM stackable_items WHERE character_id=1 AND template=?", CommonStarShard567).Scan(&old); e != nil || old != 4 {
		t.Fatalf("fixture common %d: %v", old, e)
	}
	var first [12]uint32
	for i := 0; i < 2; i++ {
		rows, common, e := s.StarShardSnapshotCounts567(ctx, 1)
		if e != nil || common != old {
			t.Fatal(rows, common, e)
		}
		if i == 0 {
			first = rows
		} else if rows != first {
			t.Fatal("migration changed set totals")
		}
	}
	var bag int
	if e = s.db.QueryRow("SELECT count(*) FROM stackable_items WHERE character_id=1 AND template BETWEEN 10415214 AND 10415226").Scan(&bag); e != nil || bag != 0 {
		t.Fatal(bag, e)
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = creditStarShard567(ctx, tx, 1, CommonStarShard567, 5); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	rows, common, e := s.StarShardSnapshotCounts567(ctx, 1)
	if e != nil || common != 9 || rows != first {
		t.Fatal(rows, common, e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = Open(f)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	rows, common, e = s.StarShardSnapshotCounts567(ctx, 1)
	if e != nil || common != 9 || rows != first {
		t.Fatal(rows, common, e)
	}
	t.Log("actual common4 migration → independent balance4, plus5→9; restart retains9; twelve set balances unchanged")
}
