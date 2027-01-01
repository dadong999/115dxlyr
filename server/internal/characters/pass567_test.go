package characters

import (
	"dnflocal/internal/catalog"
	"dnflocal/internal/pvf"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCharacterPass567DailyPremiumAndMail(t *testing.T) {
	if os.Getenv("DNF_TEST_567_CACHE") == "" || os.Getenv("DNF_TEST_SCRIPT_CACHE") == "" {
		t.Skip("requires CN 567 export")
	}
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	load := func(path string) *pvf.Archive {
		a, e := pvf.OpenScriptCache(path)
		check(e)
		a.SetPermanentItems(true)
		t.Cleanup(func() { a.Close() })
		return a
	}
	defs, e := catalog.LoadCharacterPasses567(load(os.Getenv("DNF_TEST_567_CACHE")))
	check(e)
	tickets, e := catalog.ImportUpgradeTicketCatalog(load(os.Getenv("DNF_TEST_SCRIPT_CACHE")))
	check(e)
	for _, d := range defs {
		p, e := NewPassPlan567(d, tickets)
		check(e)
		db := filepath.Join(t.TempDir(), "pass.sqlite")
		s, e := Open(db)
		check(e)
		check(s.OpenGameplay(ctx))
		check(s.OpenPass567(ctx))
		bad, e := s.Create(ctx, "Other", 0, make([]byte, 12))
		check(e)
		options := make([]byte, 12)
		options[4] = 255
		options[6] = byte(d.Growth)
		r, e := s.Create(ctx, "Pass", byte(d.Job), options)
		check(e)
		now := time.Date(2026, 12, 30, 22, 0, 0, 0, time.FixedZone("CN", 28800))
		if _, e = s.ApplyPass567(ctx, bad.ID, p, PassAction567{At: now, Activate: true}); !errors.Is(e, ErrPassRole567) {
			t.Fatal(e)
		}
		act := func(a PassAction567) PassResult567 {
			t.Helper()
			a.At = now
			o, e := s.ApplyPass567(ctx, r.ID, p, a)
			check(e)
			return o
		}
		if _, e = s.ApplyPass567(ctx, r.ID, p, PassAction567{At: now, Activate: true}); !errors.Is(e, ErrPassUnbound567) {
			t.Fatalf("implicit activation: %v", e)
		}
		if _, e = s.ApplyPass567(ctx, r.ID, p, PassAction567{At: now, Bind: true, Activate: true}); !errors.Is(e, ErrPassUnbound567) {
			t.Fatalf("combined implicit activation: %v", e)
		}
		if ok, e := s.CharacterPassUnbound567(ctx, "local-stage1", p.ID); e != nil || !ok {
			t.Fatalf("refused activation changed state: %t %v", ok, e)
		}
		st := act(PassAction567{Bind: true})
		if st.Exp != 100 || st.Premium || st.Role != r.ID {
			t.Fatal(st)
		}
		if n := act(PassAction567{Claim: true, Track: -1}).Sent; n != 1 {
			t.Fatal(n)
		}
		if _, e = s.ApplyPass567(ctx, r.ID, p, PassAction567{At: now, Claim: true, Track: 1}); !errors.Is(e, ErrPassClaim567) {
			t.Fatal(e)
		}
		for range 2 {
			st = act(PassAction567{Activate: true, Visit: true})
			if st.Exp != 100 || !st.Premium {
				t.Fatal(st)
			}
		}
		if act(PassAction567{Claim: true, Track: 1, Level: 1}).Sent != 1 {
			t.Fatal("premium missing")
		}
		if act(PassAction567{Claim: true, Track: -1}).Sent != 0 {
			t.Fatal("duplicate")
		}
		m, e := s.PendingCNMail(ctx, r.ID, true)
		check(e)
		if len(m) != 2 || m[0].Attachment.Template != d.Rewards[0][0].Template || m[1].Attachment.Template != d.Rewards[1][0].Template {
			t.Fatal(m)
		}
		check(s.ClaimCNMail(ctx, r.ID, []uint64{m[0].ID, m[1].ID}, true))
		for range 2 {
			st = act(PassAction567{Key: "run:1", Gains: map[string]uint32{"DungeonClear_ProperLevel": 4, "ClearEndkeeperOfOrder": 8, "Use_Fatigue": 30}})
		}
		if st.Exp != 500 || st.Weekly[2] != 4 || p.Level(st.PassState567) != 2 {
			t.Fatal(st)
		}
		if _, e = s.ApplyPass567(ctx, r.ID, p, PassAction567{At: now, Key: "run:1", Gains: map[string]uint32{"DungeonClear_ProperLevel": 5, "ClearEndkeeperOfOrder": 8, "Use_Fatigue": 30}}); e == nil {
			t.Fatal("conflicting repeated pass progress")
		}
		if n := act(PassAction567{Claim: true, Track: 0, Level: 2, Through: true}).Sent; n != 1 {
			t.Fatal("staged free rewards", n)
		}
		if act(PassAction567{Claim: true, Track: -1}).Sent != 1 {
			t.Fatal("second level")
		}
		check(s.Close())
		s, e = Open(db)
		check(e)
		check(s.OpenPass567(ctx))
		now = now.Add(8 * time.Hour)
		st = act(PassAction567{Visit: true, Claim: true, Track: -1})
		if st.Exp != 600 || st.Weekly[0] != 1 || st.Weekly[2] != 0 || st.Daily[1] != 0 || st.Sent != 0 || !st.Premium {
			t.Fatal(st)
		}
		check(s.Close())
	}
}
