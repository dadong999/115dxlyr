package characters

import (
	"testing"

	"dnflocal/internal/catalog"
)

func TestGuildCoinTaskPage567LegacyFull(t *testing.T) {
	tickets, _ := guildCoinTestSources(t)
	ctx, s, a, b, c := guildFixture(t)
	do := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	do("UPDATE characters SET account='deleted:3' WHERE id=?", c.ID)
	for _, id := range []int64{a.ID, b.ID, c.ID} {
		do("INSERT INTO stackable_items VALUES(?,128,?,53)", id, catalog.GuildCoinID)
	}
	lo, hi, _ := catalog.StackableSlotRange("[quest]")
	for i := lo; i <= hi; i++ {
		do("INSERT INTO stackable_items VALUES(?,?,10164787,1)", a.ID, i)
	}
	check := func(role int64, want uint16) {
		t.Helper()
		var slot, qty int
		if e := s.db.QueryRow("SELECT min(slot),sum(quantity) FROM stackable_items WHERE template=? AND character_id=?", catalog.GuildCoinID, role).Scan(&slot, &qty); e != nil || slot != int(want) || qty != 53 {
			t.Fatalf("role=%d slot=%d qty=%d error=%v", role, slot, qty, e)
		}
	}
	var blocked []int64
	n, e := s.NormalizeGuildCoinTaskPageWithReport567(ctx, tickets, func(id int64) { blocked = append(blocked, id) })
	if len(blocked) != 1 || blocked[0] != a.ID {
		t.Fatal(blocked)
	}
	if e != nil || n != 1 {
		t.Fatal(n, e)
	}
	check(a.ID, 128)
	check(b.ID, lo)
	check(c.ID, 128)
	do("DELETE FROM stackable_items WHERE character_id=? AND slot=?", a.ID, lo)
	n, e = s.NormalizeGuildCoinTaskPage567(ctx, tickets)
	if e != nil || n != 1 {
		t.Fatal(n, e)
	}
	check(a.ID, lo)
	check(b.ID, lo)
	check(c.ID, 128)
	n, e = s.NormalizeGuildCoinTaskPage567(ctx, tickets)
	if e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
