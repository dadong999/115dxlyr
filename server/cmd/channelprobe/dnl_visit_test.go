package main

import (
	"dnflocal/internal/characters"
	"testing"
	"time"
)

func TestNativeTownDispatchOwnership567(t *testing.T) {
	for _, id := range []uint16{2, 10, 35, 36, 527, 705, 1015, 1017, 1018, 1395, 1406, 1783, 2259, 2285, 2289, 2290, 2396, 2408, 2409, 2475, 2486, 2496} {
		if cn115TownOperation(id, 38, false, 22) || cn115ProtoHandlers[id] != nil {
			t.Fatalf("native command %d intercepted", id)
		}
	}
	for _, id := range []uint16{1908, 1910, 1911, 1912, 1913, 1914, 1915, 1916, 1917, 1922, 1924, 1925, 1926, 1927, 1928} {
		if cn115ProtoHandlers[id] == nil || !cn115TownOperation(id, 136, false, 22) || !cn115TownOperation(id, 150, false, 22) || cn115TownOperation(id, 238, true, 118) || cn115TownOperation(id, 40, false, 22) {
			t.Fatalf("home route %d", id)
		}
	}
	for _, id := range []uint16{1784, 1785, 1823, 1824} {
		if cn115ProtoHandlers[id] == nil || !cn115TownOperation(id, 38, false, 22) || !cn115TownOperation(id, 100, true, 69) || cn115TownOperation(id, 238, true, 118) {
			t.Fatalf("craft route %d", id)
		}
	}
	if cn115TownOperation(2399, 238, true, 118) {
		t.Fatal("hunts must pass native channel gates")
	}
}

func TestDnlVisitScopedRefresh(t *testing.T) {
	env, sent := newDnlEnv(t, 8266)
	pos := characters.Position{Town: 136}
	var v dnlVisit
	start := time.Unix(1700000000, 0)
	if err := v.arrive(env, pos, 35, nil, start); err != nil || len(*sent) == 0 || v.deadline() != start.Add(2500*time.Millisecond) {
		t.Fatalf("initialization %v %+v", err, v)
	}
	*sent = nil
	if err := v.refresh(env, start.Add(3*time.Second)); err != nil || len(*sent) == 0 || v.deadline() != start.Add(6*time.Second) {
		t.Fatalf("refresh %v %+v", err, v)
	}
	*sent = nil
	if err := v.arrive(env, pos, 35, nil, start.Add(4*time.Second)); err != nil || len(*sent) != 0 {
		t.Fatal("duplicate heartbeat", err)
	}
	env.role.ID++
	if err := v.refresh(env, start.Add(6*time.Second)); err != nil || len(*sent) != 0 {
		t.Fatal("leaked to new role", err)
	}
	if err := v.enter(env, 40, start); err != nil || !v.deadline().IsZero() {
		t.Fatal("pending refresh after exit", err)
	}
}
func TestDnlReturnFromHome567(t *testing.T) {
	origin := characters.Position{Town: 40, Area: 1, X: 650, Y: 200}
	p := dnlLoginPosition(characters.Position{Town: 150, Return: &origin})
	if p.Town != 38 || p.Area != 1 || p.Return == nil || *p.Return != origin || p.Return == &origin {
		t.Fatal(p)
	}
	if p := dnlLoginPosition(characters.Position{Town: 136, Return: &characters.Position{Town: 150}}); p.Return != nil {
		t.Fatal("recursive return")
	}
	if dnlLoginPosition(origin) != origin {
		t.Fatal("changed ordinary town")
	}
}
