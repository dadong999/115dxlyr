package main

import (
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

func TestParadoxHuntFullAndCrossRoleReplay(t *testing.T) {
	old := fameByTemplate
	defer func() { fameByTemplate = old }()
	fameByTemplate = func(uint32) (uint32, error) { return 50000, nil }
	ctx := t.Context()
	store, err := characters.Open(filepath.Join(t.TempDir(), "hunt.sqlite"), characters.Policy{InitialFatigue: 156})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.OpenGameplay(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.OpenQuestsAndWallets(ctx); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"First", "Second", "Full"} {
		role, err := store.Create(ctx, name, 0, make([]byte, 12))
		if err != nil {
			t.Fatal(err)
		}
		gear, err := store.Collect(ctx, role.ID, "gear:"+name, 100401592, 60)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.SwapEquipmentSlots(ctx, role.ID, 0, gear.Slot, 3, 12, gear.Template, 0); err != nil {
			t.Fatal(err)
		}
		env, sent := newParadoxEnv(t, role.ID)
		env.role, env.store, env.op, env.session, env.seq = &role, store, 2399, "connection", 7
		if paradoxFame(env, role.ID) < catalog.ParadoxHuntFame {
			t.Fatal("missing fame fixture")
		}
		testHunt := func(want, ok byte) {
			t.Helper()
			*sent = nil
			if handled, err := cn115OpsDispatch(env); !handled || err != nil {
				t.Fatalf("handled=%v error=%v", handled, err)
			}
			ack := paradoxPackets(*sent, 1, 2399)
			if len(ack) != 1 || len(ack[0].body) == 0 || ack[0].body[0] != ok {
				t.Fatalf("role %s hunt ack %v", name, ack)
			}
			if got := len(paradoxPackets(*sent, 0, 2843)); got != int(ok) {
				t.Fatalf("reward packets %d", got)
			}
			st, err := store.ParadoxState(ctx, role.ID, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			used, _, err := store.FatigueState(ctx, role.ID)
			if err != nil {
				t.Fatal(err)
			}
			got := rewardCount(t, env, catalog.ParadoxHuntItem)
			if st.HuntCount != int(want) || used != uint16(want)*uint16(catalog.ParadoxHuntFatigue) || used != role.FatigueUsed || got != uint32(want) {
				t.Fatalf("%s: count=%d fatigue=%d cached=%d grants=%d", name, st.HuntCount, used, role.FatigueUsed, got)
			}
		}
		if name == "Full" {
			last := fillRewardPage(t, env, 32)
			testHunt(0, 0)
			if _, err = store.ConsumeStackableCount(ctx, role.ID, last.Slot, last.Template, 1); err != nil {
				t.Fatal(err)
			}
		}
		testHunt(1, 1)
		testHunt(1, 1)
		env.seq++
		testHunt(2, 1)
		env.session = "reconnected"
		testHunt(3, 1)
		testHunt(3, 1)
		env.seq++
		testHunt(3, 0)
	}
}
