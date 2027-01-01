package characters

import (
	"reflect"
	"testing"
)

func TestBoosterBatchPermit567(t *testing.T) {
	s, role := boosterStore(t)
	ctx := t.Context()
	p := BoosterBatch567{Template: 10407640, Total: 675, Limit: 500, Key: "test-675"}
	if !reflect.DeepEqual(p.Chunks(), []uint32{500, 175}) {
		t.Fatal(p.Chunks())
	}
	if _, e := s.db.Exec("INSERT INTO stackable_items VALUES(?,72,10407640,675),(?,121,10362429,95)", role, role); e != nil {
		t.Fatal(e)
	}
	use := BoosterUse{Role: role, Slot: 72, Template: p.Template, Count: p.Total, Batch: &p, Rewards: []BoosterReward{{Template: 10362429, Count: 675, Stackable: true, StackLimit: 100, SlotMin: 121, SlotMax: 176}}}
	bad := use
	bad.Rewards = append(append([]BoosterReward{}, use.Rewards...), BoosterReward{})
	if _, _, e := s.UseBooster(ctx, bad); e == nil {
		t.Fatal("partial grant")
	}
	var n uint32
	if e := s.db.QueryRow("SELECT quantity FROM stackable_items WHERE character_id=? AND slot=72", role).Scan(&n); e != nil || n != 675 {
		t.Fatal(n, e)
	}
	u, g, e := s.UseBooster(ctx, use)
	if e != nil || u.Quantity != 0 {
		t.Fatal(u, g, e)
	}
	if e = s.db.QueryRow("SELECT sum(quantity) FROM stackable_items WHERE character_id=? AND template=10362429", role).Scan(&n); e != nil || n != 770 {
		t.Fatal(n, e)
	}
	if len(g) != 8 || g[0].Count != 5 {
		t.Fatal(g)
	}
	u2, g2, ok, e := s.BoosterReplay567(ctx, role, p.Key, 72, 675)
	if e != nil || !ok || u2.Template != u.Template || !reflect.DeepEqual(g, g2) {
		t.Fatal(u2, g2, ok, e)
	}
	if _, _, _, e = s.BoosterReplay567(ctx, role, p.Key, 72, 674); e == nil {
		t.Fatal("replay conflict")
	}
	if _, g2, e = s.UseBooster(ctx, use); e != nil || !reflect.DeepEqual(g, g2) {
		t.Fatal(g2, e)
	}
}
