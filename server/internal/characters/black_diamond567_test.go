package characters

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBlackDiamondRoster567(t *testing.T) {
	for _, v := range []struct{ used, base, bonus uint16 }{{0, 156, 32}, {15, 156, 17}, {32, 156, 0}, {40, 148, 0}, {72, 116, 0}, {156, 32, 0}, {170, 18, 0}, {188, 0, 0}} {
		role := Role{ID: 1, Slot: 0, Name: "Diamond", Level: 115, Fatigue: 188, FatigueUsed: v.used, BlackDiamond567: true}
		b, e := ListWithChannelUnlocks567([]Role{role}, nil)
		if e != nil {
			t.Fatal(e)
		}
		suffix := len(b) - 10 - 4 - 93
		if b[suffix+23] != 1 || binary.LittleEndian.Uint16(b[suffix+84:]) != v.base || binary.LittleEndian.Uint16(b[suffix+86:]) != v.bonus {
			t.Fatalf("used=%d roster values %x", v.used, b[suffix+84:suffix+88])
		}
		if v.base+v.bonus != 188-v.used {
			t.Fatal("fatigue multiplication")
		}
	}
}

func TestBlackDiamondMigrated567(t *testing.T) {
	src := os.Getenv("DNF_TEST_DIAMOND_SAVE")
	if src == "" {
		t.Skip("actual migrated snapshot")
	}
	b, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "roles.sqlite")
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Open(path, Policy{DailyFatigueReset: &FatigueResetPolicy{Hour: 6, UTCOffsetMinutes: 480}})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.EnableBlackDiamond567()
	ctx := t.Context()
	now := time.Now()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.syncBlackDiamondFatigue567(ctx, tx, now); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	var n, total, used int
	if e = s.db.QueryRow("SELECT count(*),sum(fatigue),sum(fatigue_used) FROM characters WHERE account='local-stage1'").Scan(&n, &total, &used); e != nil {
		t.Fatal(e)
	}
	if n != 71 || total != n*188 {
		t.Fatalf("roles=%d total cap=%d", n, total)
	}
	tx, e = s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.syncBlackDiamondFatigue567(ctx, tx, now); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	var after int
	if e = s.db.QueryRow("SELECT sum(fatigue_used) FROM characters WHERE account='local-stage1'").Scan(&after); e != nil || after != used {
		t.Fatalf("used changed %d -> %d %v", used, after, e)
	}
	until, e := s.BlackDiamondUntil567(ctx, 1)
	if e != nil || until <= now.Unix() {
		t.Fatalf("real account entitlement missing %v", e)
	}
	tx, e = s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.syncBlackDiamondFatigue567(ctx, tx, time.Unix(until, 0)); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	if e = s.db.QueryRow("SELECT sum(fatigue),sum(fatigue_used) FROM characters WHERE account='local-stage1'").Scan(&total, &after); e != nil || total != 71*156 || after != used {
		t.Fatalf("expiry cap/usage %d %d %v", total, after, e)
	}
	t.Logf("71 migrated roles: cap188, repeat unchanged; expiry156; kept aggregate spent=%d", used)
	// An expired entitlement must not create negative fatigue or reimburse
	// points already used on that day. After normal reset, cap is base.
	if _, e = s.db.Exec("UPDATE characters SET fatigue=188,fatigue_used=170 WHERE id=1"); e != nil {
		t.Fatal(e)
	}
	tx, e = s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.syncBlackDiamondFatigue567(ctx, tx, time.Unix(until, 0)); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	u, l, e := s.FatigueState(ctx, 1)
	if e != nil || u != 170 || l != 170 {
		t.Fatalf("expiry over limit %d/%d %v", u, l, e)
	}
	if _, e = s.db.Exec("UPDATE characters SET fatigue_used=0 WHERE id=1"); e != nil {
		t.Fatal(e)
	}
	tx, e = s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.syncBlackDiamondFatigue567(ctx, tx, time.Unix(until+86400, 0)); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	u, l, e = s.FatigueState(ctx, 1)
	if e != nil || u != 0 || l != 156 {
		t.Fatalf("after daily reset %d/%d %v", u, l, e)
	}

}

func TestBlackDiamondSelection567(t *testing.T) {
	now := time.Now()
	r := Role{ID: 1, Name: "Test", Level: 115, CreatedAt: now.Format(time.RFC3339Nano), Fatigue: 188, FatigueUsed: 40, BlackDiamond567: true, BlackDiamondUntil567: now.Add(24 * time.Hour).Unix()}
	b, e := SelectSuccess565(r)
	if e != nil {
		t.Fatal(e)
	}
	if len(b) != 250 || b[17] != 1 || b[18] != 56 || binary.LittleEndian.Uint64(b[19:27]) < 86395 {
		t.Fatalf("wrong service body %d %x", len(b), b[17:27])
	}
	if binary.LittleEndian.Uint16(b[11:13]) != 40 || binary.LittleEndian.Uint16(b[13:15]) != 188 {
		t.Fatal("fatigue changed")
	}
	r.BlackDiamondUntil567 = now.Unix() - 1
	b, e = SelectSuccess565(r)
	if e != nil || len(b) != 241 || b[17] != 0 {
		t.Fatal("expired entitlement projected", e)
	}
}
