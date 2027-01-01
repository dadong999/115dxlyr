package main

import (
	"math"
	"testing"
	"time"
)

func TestDnlDailyMissionBagFallbackAndRollback(t *testing.T) {
	for _, full := range []bool{false, true} {
		env, sent := newDnlEnv(t, 8301)
		ctx := t.Context()
		env.itemInfo = stubDnlItems("[booster]")
		env.op, env.raw, env.plain = 1916, make([]byte, 21), []byte{21}
		p := dnlPeriod6h(time.Now())
		if err := env.store.DnlSaveMissions(ctx, env.role.ID, p, [3]uint32{20, 21, 22}, [3]int{0, 1, 0}); err != nil {
			t.Fatal(err)
		}
		claim := func(want byte, progress int) {
			t.Helper()
			*sent = nil
			if _, err := cn115OpsDispatch(env); err != nil {
				t.Fatal(err)
			}
			ack, ok := findDnlPacket(*sent, 1, 1916)
			if !ok || len(ack.body) != 1 || ack.body[0] != want {
				t.Fatalf("claim: %v", ack)
			}
			_, state, err := env.store.DnlMissions(ctx, env.role.ID, p, nil)
			if err != nil || state != [3]int{0, progress, 0} {
				t.Fatalf("mission state %v %v", state, err)
			}
		}
		wantBoxes, wantBalance := uint32(1), uint32(75)
		if full {
			fillRewardPage(t, env, 32)
			if err := env.store.DnlSetSealBalance(ctx, env.role.ID, math.MaxUint32); err != nil {
				t.Fatal(err)
			}
			claim(0, 1)
			wantBoxes, wantBalance = 0, 75+dnlDailyMissionSealReward
		}
		if err := env.store.DnlSetSealBalance(ctx, env.role.ID, 75); err != nil {
			t.Fatal(err)
		}
		claim(1, 255)
		env.seq++
		claim(0, 255)
		if n := rewardCount(t, env, dnlDailyMissionBoxItem); n != wantBoxes {
			t.Fatalf("got %d boxes", n)
		}
		if n, err := env.store.DnlSealBalance(ctx, env.role.ID); err != nil || n != wantBalance {
			t.Fatalf("seals %d %v", n, err)
		}
	}
}
