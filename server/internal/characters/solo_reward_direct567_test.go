package characters

import "testing"

func TestSoloDirect567(t *testing.T) {
	s, role := cnMailStore(t)
	ctx := t.Context()
	rewards := soloTestRewards()
	for i := 0; i < 2; i++ {
		paid, e := s.SettleSoloDirect(ctx, role, "direct", 106, "w", 1, rewards)
		if e != nil || !paid {
			t.Fatal(paid, e)
		}
	}
	rows, e := s.Items(ctx, role)
	if e != nil {
		t.Fatal(e)
	}
	found := map[uint32]uint32{}
	for _, it := range rows {
		if it.ID > 0 {
			found[it.Template]++
		} else {
			found[it.Template] += it.Quantity
		}
	}
	if found[rewards[0].Template] != 2 || found[rewards[1].Template] != 1 {
		t.Fatal(found)
	}
	m, e := s.PendingCNMail(ctx, role, true)
	if e != nil || len(m) != 0 {
		t.Fatal(m, e)
	}
	if paid, e := s.SettleSolo(ctx, role, "direct", 106, "w", 1, rewards); e != nil || !paid {
		t.Fatal(paid, e)
	}
	m, e = s.PendingCNMail(ctx, role, true)
	if e != nil || len(m) != 0 {
		t.Fatal("cross-mode replay", m, e)
	}
}

func TestSoloDirectOverflow567(t *testing.T) {
	s, role := cnMailStore(t)
	ctx := t.Context()
	if _, e := s.db.Exec("WITH RECURSIVE slots(i) AS (SELECT 9 UNION ALL SELECT i+1 FROM slots WHERE i<64) INSERT INTO items(character_id,space,slot,template,durability,origin) SELECT ?,0,i,101010373,35,'fill:'||i FROM slots", role); e != nil {
		t.Fatal(e)
	}
	rewards := soloTestRewards()
	if paid, e := s.SettleSoloDirect(ctx, role, "overflow", 106, "w", 1, rewards); e != nil || !paid {
		t.Fatal(paid, e)
	}
	m, e := s.PendingCNMail(ctx, role, true)
	if e != nil || len(m) != 1 || m[0].Attachment.Template != rewards[1].Template {
		t.Fatal(m, e)
	}
	var n uint32
	if e = s.db.QueryRow("SELECT sum(quantity) FROM stackable_items WHERE character_id=? AND template=?", role, rewards[0].Template).Scan(&n); e != nil || n != 2 {
		t.Fatal(n, e)
	}
}
