package characters

import (
	"dnflocal/internal/catalog"
	"encoding/binary"
	"testing"
	"time"
)

func TestBoosterVaultPotionAfterBatch567(t *testing.T) {
	for _, mode := range []string{"control", "batch", "timed", "full"} {
		t.Run(mode, func(t *testing.T) {
			ck := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			s, r := boosterStore(t)
			ctx := t.Context()
			ck(s.OpenQuestsAndWallets(ctx))
			do := func(q string, args ...any) { t.Helper(); _, e := s.db.Exec(q, args...); ck(e) }
			do(accountVaultSchema)
			do("UPDATE characters SET account='a',level=115 WHERE id=?", r)
			do("INSERT INTO stackable_items VALUES(?,65,10315001,3),(?,66,2660671,5)", r, r)
			b := make([]byte, 212)
			le := binary.LittleEndian
			le.PutUint16(b, 66)
			le.PutUint32(b[2:], 2660671)
			le.PutUint32(b[6:], 5)
			now := time.Unix(1800000000, 0)
			if mode == "timed" {
				le.PutUint32(b[56:], uint32(now.Unix()+7200))
			}
			// Snapshot as written by the account vault when placing a potion in the bag.
			do("INSERT INTO account_vault_stack_state VALUES(?,0,66,2660671,?)", r, b)
			want, boxes := 5, 3
			if mode != "control" {
				p := BoosterBatch567{Template: 10315001, Total: 2, Limit: 100, Key: "new"}
				reward := BoosterReward{Template: 2660671, Count: 2, Stackable: true, StackLimit: 100, SlotMin: 65, SlotMax: 120}
				if mode == "full" {
					reward.SlotMax = 66
					reward.StackLimit = 6
				}
				use := BoosterUse{Role: r, Origin: "booster:test", Count: 2, Batch: &p, Slot: 65, Template: 10315001, Rewards: []BoosterReward{reward}}
				_, g, e := s.UseBooster(ctx, use)
				if mode == "full" {
					if e == nil || e.Error() != "booster reward bag full" {
						t.Fatalf("expected full bag error, got %v", e)
					}
				} else {
					ck(e)
					_, _, e = s.UseBooster(ctx, use)
					ck(e)
					boxes = 1
					if mode == "batch" {
						want = 7
					}
					if len(g) != 1 || g[0].Count != 2 || mode == "timed" && g[0].Slot == 66 {
						t.Fatalf("unexpected grant: %v", g)
					}
					if mode == "timed" {
						var q int
						ck(s.db.QueryRow("SELECT quantity FROM stackable_items WHERE character_id=? AND template=2660671 AND slot=?", r, g[0].Slot).Scan(&q))
						if q != 2 {
							t.Fatal(q)
						}
					}
				}
			}
			var n, boxCount int
			var buf []byte
			ck(s.db.QueryRow("SELECT quantity FROM stackable_items WHERE character_id=? AND slot=65", r).Scan(&boxCount))
			ck(s.db.QueryRow("SELECT i.quantity,a.state FROM stackable_items i JOIN account_vault_stack_state a USING(character_id,slot,template) WHERE i.slot=66 AND i.character_id=? AND a.space=0", r).Scan(&n, &buf))
			if n != want || int(le.Uint32(buf[6:])) != want || le.Uint32(buf[56:]) != le.Uint32(b[56:]) || boxCount != boxes {
				t.Fatalf("quantity=%d raw=%d deadline=%d boxes=%d", n, le.Uint32(buf[6:]), le.Uint32(buf[56:]), boxCount)
			}
			req := make([]byte, 16)
			le.PutUint16(req, 66)
			le.PutUint32(req[7:], 2660671)
			result, e := s.UseVaultRecovery567(ctx, r, "consume", req, catalog.ShopMedicine{Template: 2660671, Group: 2, CooldownMS: 10000, MinimumLevel: 1}, now)
			ck(e)
			if int(result.Item.Quantity) != want-1 {
				t.Fatal("potion did not decrement")
			}
		})
	}
}
