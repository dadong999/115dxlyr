package characters

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAbyssScaleShopCharacterQuota(t *testing.T) {
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "shop.sqlite")
	open := func() *Store {
		t.Helper()
		s, err := Open(path)
		check(err)
		check(s.OpenGameplay(ctx))
		check(s.OpenQuests(ctx))
		return s
	}
	s := open()
	defer func() { s.Close() }()
	one, err := s.Create(ctx, "First", 0, make([]byte, 12))
	check(err)
	two, err := s.Create(ctx, "Second", 0, make([]byte, 12))
	check(err)
	buy := func(role int64, qty uint32) error {
		t.Helper()
		r := BuyRequest{Shop: 100000694, NPC: 100001774, Slot: 501, Template: AbyssScaleBox, Quantity: qty, PacketType: 7}
		_, _, err := s.BuyItem(ctx, role, "shop", r, 10000, 0, true, 0, 65, 65)
		return err
	}
	state := func(role int64, bought, gold, bags uint32) {
		t.Helper()
		n, err := s.AbyssScaleBought(ctx, role)
		check(err)
		g, err := s.Gold(ctx, role)
		check(err)
		var items uint32
		check(s.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(quantity),0) FROM stackable_items WHERE character_id=? AND template=?", role, AbyssScaleBox).Scan(&items))
		if n != bought || g != gold || items != bags {
			t.Fatalf("role %d got bought/gold/boxes %d/%d/%d, want %d/%d/%d", role, n, g, items, bought, gold, bags)
		}
	}
	if err = buy(one.ID, 1); err == nil {
		t.Fatal("purchase without funds")
	}
	state(one.ID, 0, 0, 0)
	_, err = s.CollectGold(ctx, one.ID, "one", 200000)
	check(err)
	_, err = s.CollectGold(ctx, two.ID, "two", 200000)
	check(err)
	if err = buy(one.ID, 13); !errors.Is(err, ErrAbyssScaleLimit) {
		t.Fatal("single oversized order", err)
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO stackable_items VALUES(?,65,999,1)", one.ID)
	check(err)
	if err = buy(one.ID, 4); err == nil {
		t.Fatal("accepted purchase with full bag")
	}
	state(one.ID, 0, 200000, 0)
	_, err = s.db.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=?", one.ID)
	check(err)
	check(buy(one.ID, 5))
	check(buy(one.ID, 6))
	if err = buy(one.ID, 2); !errors.Is(err, ErrAbyssScaleLimit) {
		t.Fatal("partial overrun", err)
	}
	state(one.ID, 11, 90000, 11)
	// Consuming or moving an existing stack does not refund the quota.
	_, err = s.db.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=?", one.ID)
	check(err)
	check(s.Close())
	s = open()
	state(one.ID, 11, 90000, 0)
	check(buy(one.ID, 1))
	if err = buy(one.ID, 1); !errors.Is(err, ErrAbyssScaleLimit) {
		t.Fatal("thirteenth item", err)
	}
	state(one.ID, 12, 80000, 1)
	check(buy(two.ID, 12))
	state(two.ID, 12, 80000, 12)
}
