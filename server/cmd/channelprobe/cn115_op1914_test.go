package main

import (
	"encoding/binary"
	"fmt"
	"testing"
	"time"
)

func TestDnlCommissionAtomicClaim(t *testing.T) {
	const npc = 400001303
	for _, scenario := range []string{"missing_second_definition", "only_one_free_slot", "success"} {
		t.Run(scenario, func(t *testing.T) {
			env, sent := newDnlEnv(t, 8801)
			ctx := t.Context()
			role := env.role.ID
			now := uint32(time.Now().Unix())
			start, end := now-21601, now-1
			if err := env.store.DnlSetCommission(ctx, role, npc, start, end); err != nil {
				t.Fatal(err)
			}
			env.op = 1914
			env.raw = make([]byte, 21)
			env.plain = make([]byte, 8)
			binary.LittleEndian.PutUint32(env.plain[1:], npc)
			// A retried start must not replace an unclaimed commission.
			env.plain[0] = 1
			if err := dnlCommission(env); err != nil {
				t.Fatal(err)
			}
			if s, e, ok, err := env.store.DnlCommission(ctx, role, npc); err != nil || !ok || s != start || e != end {
				t.Fatalf("start overwrote claim: %v %v %v %v", s, e, ok, err)
			}
			env.itemInfo = func(item uint32) (string, bool, uint32, bool) {
				return "[booster]", true, 0, scenario != "missing_second_definition" || item != 10334691
			}
			if scenario == "only_one_free_slot" {
				for i := 0; i < 31; i++ {
					if _, err := env.store.GrantBagItem(ctx, role, fmt.Sprintf("filler:%d", i), uint32(300000000+i), 1, 1, "[booster]"); err != nil {
						t.Fatal(err)
					}
				}
			}
			env.plain[0] = 2
			want := scenario == "success"
			for attempt := 0; attempt < 2; attempt++ {
				*sent = nil
				if err := dnlCommission(env); err != nil {
					t.Fatal(err)
				}
				_, popup := findDnlPacket(*sent, 1, 1914)
				if popup != (want && attempt == 0) {
					t.Fatalf("attempt %d popup=%v", attempt, popup)
				}
				if _, _, pending, err := env.store.DnlCommission(ctx, role, npc); err != nil || pending == want {
					t.Fatalf("pending=%v err=%v", pending, err)
				}
				items, err := env.store.Items(ctx, role)
				if err != nil {
					t.Fatal(err)
				}
				actual := map[uint32]uint32{}
				for _, it := range items {
					actual[it.Template] += it.Quantity
				}
				var expected uint32
				if want {
					expected = 1
				}
				for _, item := range dnlCommissionRewardIDs(npc) {
					if actual[item] != expected {
						t.Fatalf("item %d: received %d, want %d", item, actual[item], expected)
					}
				}
			}
		})
	}
}
