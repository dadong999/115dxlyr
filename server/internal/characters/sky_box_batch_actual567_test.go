package characters

import (
	"dnflocal/internal/catalog"
	"dnflocal/internal/pvf"
	"os"
	"reflect"
	"testing"
)

func TestSkyActual675BoxBatch567(t *testing.T) {
	path := os.Getenv("DNF_TEST_SKY_567")
	if path == "" {
		t.Skip("requires real CN567 source")
	}
	a, e := pvf.OpenScriptCache(path)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	r, e := catalog.LoadSkyFeature567(a)
	if e != nil {
		t.Fatal(e)
	}
	ctx, s, x, _, _ := guildFixture(t)
	if _, e = s.db.Exec("INSERT INTO stackable_items VALUES(?,95,10407640,675)", x.ID); e != nil {
		t.Fatal(e)
	}
	bad := BoosterBatch567{Template: 10407640, Total: 676, Limit: 1500, Key: "too-many"}
	if _, _, e = s.SkyOpenRewardBox567(ctx, x.ID, r, 95, 676, "sky-too-many", bad); e == nil {
		t.Fatal("overdraw accepted")
	}
	p := BoosterBatch567{Template: 10407640, Total: 675, Limit: 1500, Key: "real-675"}
	box, g, e := s.SkyOpenRewardBox567(ctx, x.ID, r, 95, 675, "sky-675", p)
	if e != nil || box.Template != 10407640 || box.Quantity != 0 {
		t.Fatal(box, g, e)
	}
	var n uint32
	for _, v := range g {
		if v.Template != 10362429 {
			t.Fatal(v)
		}
		n += v.Count
	}
	if n != 675 {
		t.Fatal(n)
	}
	q, gg, ok, e := s.BoosterReplay567(ctx, x.ID, p.Key, 95, 675)
	if e != nil || !ok || !reflect.DeepEqual(q, box) || !reflect.DeepEqual(g, gg) {
		t.Fatal(q, gg, ok, e)
	}
	if _, gg, e = s.SkyOpenRewardBox567(ctx, x.ID, r, 95, 675, "sky-675", p); e != nil || !reflect.DeepEqual(g, gg) {
		t.Fatal(gg, e)
	}
	if e = s.db.QueryRow("SELECT sum(quantity) FROM stackable_items WHERE character_id=? AND template=10362429", x.ID).Scan(&n); e != nil || n != 675 {
		t.Fatal(n, e)
	}
}
