package characters

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/pvf"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func guildCoinTestSources(t *testing.T) (*catalog.UpgradeTicketCatalog, *catalog.GuildProgressRules) {
	t.Helper()
	p := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if p == "" {
		t.Skip("actual CN cache required")
	}
	a, e := pvf.OpenScriptCache(p)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { a.Close() })
	a.SetPermanentItems(true)
	tickets, e := catalog.ImportUpgradeTicketCatalog(a)
	if e != nil || !tickets.GuildCoinTaskSource567() {
		t.Fatal(e)
	}
	g, e := catalog.ImportGuildProgressRules(a)
	if e != nil {
		t.Fatal(e)
	}
	item, ok := tickets.StackableDef(catalog.GuildCoinID)
	if !ok || item.Kind != "[quest]" || g.RewardItems[catalog.GuildCoinID].Kind != "[quest]" || g.CoinCap[4] != 30000 {
		t.Fatal(item.Kind, g.CoinCap)
	}
	return tickets, g
}
func TestGuildCoinTaskPage567Actual(t *testing.T) {
	tickets, r := guildCoinTestSources(t)
	ctx, s, a, b, _ := guildFixture(t)
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	const account = "local-stage1"
	id, e := s.FoundGuild(ctx, account, a.ID, GuildFoundingPlan{RequestID: "found-guild-coin", Name: "Coin", Fee: 300000, PermitApproved: true}, now)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.RequestGuildJoin(ctx, account, b.ID, id, "", now); e != nil {
		t.Fatal(e)
	}
	if e = s.DecideGuildJoin(ctx, account, a.ID, b.ID, "approve", true, now); e != nil {
		t.Fatal(e)
	}
	for _, v := range []struct {
		role      int64
		slot      uint16
		id, count uint32
	}{{a.ID, 128, catalog.GuildCoinID, 993230}, {a.ID, 177, catalog.GuildCoinID, 170}, {b.ID, 128, catalog.GuildCoinID, 50}, {b.ID, 177, catalog.GuildCoinID, 50}, {a.ID, 178, 10164787, 2}} {
		if _, e = s.db.Exec("INSERT INTO stackable_items VALUES(?,?,?,?)", v.role, v.slot, v.id, v.count); e != nil {
			t.Fatal(e)
		}
	}
	n, e := s.NormalizeGuildCoinTaskPage567(ctx, tickets)
	if e != nil || n != 2 {
		t.Fatal(n, e)
	}
	check := func(role int64, want uint32) {
		t.Helper()
		rows, e := s.Items(ctx, role)
		if e != nil {
			t.Fatal(e)
		}
		var qty uint32
		for _, v := range rows {
			if v.Template == catalog.GuildCoinID {
				if v.Slot < 177 || v.Slot > 232 {
					t.Fatal(v)
				}
				qty += v.Quantity
			}
		}
		if qty != want {
			t.Fatal(role, qty, want)
		}
	}
	check(a.ID, 993400)
	check(b.ID, 100)
	n, e = s.NormalizeGuildCoinTaskPage567(ctx, tickets)
	if e != nil || n != 0 {
		t.Fatal(n, e)
	}
	// Existing legitimate high balance blocks ordinary issuance without deleting it.
	g, e := s.RecordGuildAttendance(ctx, account, a.ID, r, now)
	if e != nil || g.Coins != 0 {
		t.Fatal(g, e)
	}
	check(a.ID, 993400)
	g, e = s.RecordGuildAttendance(ctx, account, b.ID, r, now)
	if e != nil || g.Coins != 50 {
		t.Fatal(g, e)
	}
	check(b.ID, 150)
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = guildChargeCurrency(ctx, tx, id, a.ID, 2, 6600); e != nil {
		tx.Rollback()
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	check(a.ID, 986800)
	// Old catalog kind can still be stale, but actual persisted page wins.
	if v, e := s.GrantBagItem(ctx, a.ID, "legacy-meta-stale", catalog.GuildCoinID, 10, 0, "[material]"); e != nil || v.Slot != 177 {
		t.Fatal(v, e)
	}
	check(a.ID, 986810)
	if _, e = s.GrantBagItem(ctx, a.ID, "legacy-meta-stale", catalog.GuildCoinID, 10, 0, "[material]"); e != nil {
		t.Fatal(e)
	}
	check(a.ID, 986810)
	if compatibleBagSlot(catalog.Item{ID: catalog.GuildCoinID, Kind: "[material]", Stackable: true}, 128) || !compatibleBagSlot(catalog.Item{ID: catalog.GuildCoinID, Kind: "[material]", Stackable: true}, 177) {
		t.Fatal("incorrect move page")
	}
	var qty int
	if e = s.db.QueryRow("SELECT quantity FROM stackable_items WHERE character_id=? AND slot=178 AND template=10164787", a.ID).Scan(&qty); e != nil || qty != 2 {
		t.Fatal(qty, e)
	}
}
func TestGuildCoinTaskPage567RealSnapshot(t *testing.T) {
	p := os.Getenv("DNF_TEST_GUILD_COIN_SNAPSHOT")
	if p == "" {
		t.Skip("snapshot not supplied")
	}
	tickets, _ := guildCoinTestSources(t)
	bytes, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	dst := filepath.Join(t.TempDir(), "snapshot.sqlite")
	if e = os.WriteFile(dst, bytes, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Open(dst)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ctx := context.Background()
	if e = s.OpenGameplay(ctx); e != nil {
		t.Fatal(e)
	}
	totals := func() map[int64]uint64 {
		rows, e := s.db.Query("SELECT character_id,SUM(quantity) FROM stackable_items WHERE template=? GROUP BY character_id", catalog.GuildCoinID)
		if e != nil {
			t.Fatal(e)
		}
		defer rows.Close()
		out := map[int64]uint64{}
		for rows.Next() {
			var id int64
			var qty uint64
			if e = rows.Scan(&id, &qty); e != nil {
				t.Fatal(e)
			}
			out[id] = qty
		}
		return out
	}
	before := totals()
	var roles int
	if e = s.db.QueryRow("SELECT COUNT(*) FROM characters WHERE account<>'' AND account NOT LIKE 'deleted:%'").Scan(&roles); e != nil || roles != 71 {
		t.Fatal(roles, e)
	}
	n, e := s.NormalizeGuildCoinTaskPage567(ctx, tickets)
	if e != nil {
		t.Fatal(e)
	}
	after := totals()
	if !reflect.DeepEqual(before, after) {
		t.Fatal(before, after)
	}
	var wrong int
	if e = s.db.QueryRow("SELECT COUNT(*) FROM stackable_items WHERE template=? AND slot NOT BETWEEN 177 AND 232", catalog.GuildCoinID).Scan(&wrong); e != nil || wrong != 0 {
		t.Fatal(wrong, e)
	}
	var integrity string
	if e = s.db.QueryRow("PRAGMA quick_check").Scan(&integrity); e != nil || integrity != "ok" {
		t.Fatal(integrity, e)
	}
	t.Log("roles", roles, "normalized", n, "coin ownership conserved")
}
