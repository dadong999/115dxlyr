package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

func TestCharacterPassNativeActualProgress567(t *testing.T) {
	snap := os.Getenv("DNF_TEST_PASS_REAL_SNAPSHOT")
	ev := os.Getenv("DNF_TEST_567_CACHE")
	sc := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if snap == "" || ev == "" || sc == "" {
		t.Skip("requires actual CN catalog and readonly character snapshot")
	}
	ctx := t.Context()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	raw, e := os.ReadFile(snap)
	must(e)
	path := filepath.Join(t.TempDir(), "clone.sqlite")
	must(os.WriteFile(path, raw, 0600))
	open := func(path string) *pvf.Archive {
		a, e := pvf.OpenScriptCache(path)
		must(e)
		a.SetPermanentItems(true)
		t.Cleanup(func() { a.Close() })
		return a
	}
	defs, e := catalog.LoadCharacterPasses567(open(ev))
	must(e)
	tickets, e := catalog.ImportUpgradeTicketCatalog(open(sc))
	must(e)
	s, e := characters.Open(path)
	must(e)
	must(s.OpenGameplay(ctx))
	must(s.OpenPass567(ctx))
	roles, e := s.List(ctx)
	must(e)
	if len(roles) != 71 {
		t.Fatal("actual fixture expected 71 roles", len(roles))
	}
	p, e := characters.NewPassPlan567(defs[802], tickets)
	must(e)
	var role characters.Role
	for _, v := range roles {
		if uint32(v.Profession) == p.Job && uint32(v.Growth) == p.Growth && v.Slot == 68 {
			role = v
			break
		}
	}
	if role.ID != 69 {
		t.Fatal("real Stage81 designation doesn't identify breaker", role.ID, role.Slot)
	}
	st, e := s.BindNativePassSlot567(ctx, p, role.Slot)
	must(e)
	if st.Role != 69 || st.Exp != 0 {
		t.Fatal(st)
	}
	now := time.Date(2027, 1, 1, 16, 30, 0, 0, time.FixedZone("CN", 28800))
	result, e := s.ApplyPass567(ctx, role.ID, p, characters.PassAction567{At: now, Visit: true})
	must(e)
	if result.Role != 69 || result.Exp != 100 || result.Daily[0] != 1 || result.Weekly[0] != 1 {
		t.Fatal(result)
	}
	var got []byte
	send := func(k byte, op uint16, b []byte) error {
		if k != 0 || op != 2096 {
			t.Fatal(k, op)
		}
		got = append([]byte(nil), b...)
		return nil
	}
	must(syncNativeCharacterPassBound567(s, p, send, nil))
	if len(got) != 1978 || got[0] != 1 || binary.LittleEndian.Uint16(got[1:]) != 1 || binary.LittleEndian.Uint32(got[3:]) != 100 || binary.LittleEndian.Uint32(got[23:]) != 68 || binary.LittleEndian.Uint32(got[29:]) != p.Daily[0].ID || binary.LittleEndian.Uint32(got[33:]) != 1 || binary.LittleEndian.Uint32(got[37:]) != 2 {
		t.Fatal("actual bound profile", len(got))
	}
	must(s.Close())
	s, e = characters.Open(path)
	must(e)
	defer s.Close()
	must(s.OpenGameplay(ctx))
	must(s.OpenPass567(ctx))
	got = nil
	must(syncUnboundCharacterPass567(s, map[uint32]*characters.PassPlan567{802: p}, send, nil))
	if len(got) != 1978 || binary.LittleEndian.Uint32(got[3:]) != 100 || binary.LittleEndian.Uint32(got[23:]) != 68 {
		t.Fatal("relogin projection lost progress")
	}
	st, slot, e := s.NativePassProfile567(ctx, p)
	must(e)
	if slot != 68 || st.Role != 69 || st.Weekly[0] != 1 {
		t.Fatal("fixed attendance record lost", st, slot)
	}
	t.Log("71-role clone: slot68→ID69, bind/visit 100XP, daily completed, weekly fixed1 retained, relog preserves same wire")
}
