package characters

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/pvf"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestPrimerCraftActual567(t *testing.T) {
	cache := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if cache == "" {
		t.Skip("actual source catalog")
	}
	a, e := pvf.OpenScriptCache(cache)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	rule, e := catalog.ImportPrimerPieces567(a)
	if e != nil {
		t.Fatal(e)
	}
	if len(rule.Recipes) != 24 || rule.Maximum != 9999 {
		t.Fatal("incomplete extraction rules")
	}
	eq, e := catalog.NewPVFEquipmentLookup(a)
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct{ output, piece, threshold, route uint32 }{{100401626, 10415222, 1000, 1}, {100401627, 10415222, 1500, 2}} {
		t.Run(fmt.Sprint(tc.output), func(t *testing.T) {
			rec := rule.Recipes[tc.output]
			if rec.Piece != tc.piece || rec.Required != tc.threshold || len(rec.Routes[tc.route]) != 3 {
				t.Fatal(rec)
			}
			p := filepath.Join(t.TempDir(), "roles.sqlite")
			s, e := Open(p)
			if e != nil {
				t.Fatal(e)
			}
			defer s.Close()
			ctx := context.Background()
			ck := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			ck(s.OpenGameplay(ctx))
			ck(s.OpenQuestsAndWallets(ctx))
			role, e := s.Create(ctx, "PrimerFixture", 0, make([]byte, 10))
			ck(e)
			if role.ID != 1 {
				t.Fatal("unexpected fixture role")
			}
			_, e = s.db.Exec("INSERT INTO wallets(character_id,gold) VALUES(1,0) ON CONFLICT(character_id) DO NOTHING")
			ck(e)
			_, _, e = s.StarShardSnapshotCounts567(ctx, 1)
			ck(e)
			// Seed an independent native test ledger, not a pre-existing player's inventory.
			seed := func(id, n uint32) {
				t.Helper()
				if id == 0 {
					_, e = s.db.Exec("UPDATE wallets SET gold=? WHERE character_id=1", n)
					ck(e)
					return
				}
				if IsStarShard567(id) {
					_, e = s.db.Exec("INSERT INTO star_shards567(role,template,total) VALUES(1,?,?) ON CONFLICT(role,template) DO UPDATE SET total=excluded.total", id, n)
					ck(e)
					return
				}
				_, e = s.db.Exec("DELETE FROM stackable_items WHERE character_id=1 AND template=?", id)
				ck(e)
				var slot uint16
				ck(s.db.QueryRow(`WITH RECURSIVE slots(i) AS (SELECT 121 UNION ALL SELECT i+1 FROM slots WHERE i<176) SELECT i FROM slots WHERE NOT EXISTS(SELECT 1 FROM stackable_items WHERE character_id=1 AND slot=i) AND NOT EXISTS(SELECT 1 FROM items WHERE character_id=1 AND space=0 AND slot=i) LIMIT 1`).Scan(&slot))
				_, e = s.db.Exec("INSERT INTO stackable_items VALUES(1,?,?,?)", slot, id, n)
				ck(e)
			}
			balance := func(id uint32) uint32 {
				t.Helper()
				var n uint32
				if id == 0 {
					ck(s.db.QueryRow("SELECT gold FROM wallets WHERE character_id=1").Scan(&n))
				} else if IsStarShard567(id) {
					ck(s.db.QueryRow("SELECT total FROM star_shards567 WHERE role=1 AND template=?", id).Scan(&n))
				} else {
					ck(s.db.QueryRow("SELECT coalesce(sum(quantity),0) FROM stackable_items WHERE character_id=1 AND template=?", id).Scan(&n))
				}
				return n
			}
			for _, v := range rec.Routes[tc.route] {
				seed(v.ID, v.Count)
			}
			seed(rec.Piece, rec.Required-1)
			if _, _, e = s.CraftPrimer567(ctx, 1, tc.output, tc.route, "too-early", rule, eq.Item); e == nil {
				t.Fatal("99.9% accepted")
			}
			if balance(rec.Piece) != rec.Required-1 {
				t.Fatal("failed threshold consumed shards")
			}
			for _, v := range rec.Routes[tc.route] {
				if balance(v.ID) != v.Count {
					t.Fatal("failed threshold consumed fee")
				}
			}
			seed(rec.Piece, rec.Required)
			if _, _, e = s.CraftPrimer567(ctx, 1, 999999, tc.route, "bad-output", rule, eq.Item); e == nil {
				t.Fatal("invalid output accepted")
			}
			// Occupy all equipment rows in the copy; exact 100% cannot be consumed.
			_, e = s.db.Exec(`WITH RECURSIVE slots(i) AS (SELECT 9 UNION ALL SELECT i+1 FROM slots WHERE i<64) INSERT INTO items(character_id,space,slot,template,durability,origin) SELECT 1,0,i,100261068,0,'primer-craft-full-fixture:'||i FROM slots WHERE NOT EXISTS(SELECT 1 FROM items WHERE character_id=1 AND space=0 AND slot=i) AND NOT EXISTS(SELECT 1 FROM stackable_items WHERE character_id=1 AND slot=i)`)
			ck(e)
			if _, _, e = s.CraftPrimer567(ctx, 1, tc.output, tc.route, "full", rule, eq.Item); e == nil {
				t.Fatal("full bag accepted")
			}
			if balance(rec.Piece) != rec.Required {
				t.Fatal("full bag consumed shards")
			}
			for _, v := range rec.Routes[tc.route] {
				if balance(v.ID) != v.Count {
					t.Fatal("full bag consumed fee")
				}
			}
			_, e = s.db.Exec("DELETE FROM items WHERE character_id=1 AND origin LIKE 'primer-craft-full-fixture:%'")
			ck(e)
			v, replay, e := s.CraftPrimer567(ctx, 1, tc.output, tc.route, "one-craft", rule, eq.Item)
			if e != nil || replay || v.Item.Template != tc.output || v.Used != tc.threshold {
				t.Fatal(v, replay, e)
			}
			if balance(rec.Piece) != 0 {
				t.Fatal("100% requirement not charged exactly")
			}
			for _, v := range rec.Routes[tc.route] {
				if balance(v.ID) != 0 {
					t.Fatal("fee not charged exactly", v)
				}
			}
			v2, replay, e := s.CraftPrimer567(ctx, 1, tc.output, tc.route, "one-craft", rule, eq.Item)
			if e != nil || !replay || v2.Item.ID != v.Item.ID {
				t.Fatal("duplicate produced another", v2, replay, e)
			}
			ck(s.Close())
			s, e = Open(p)
			ck(e)
			defer s.Close()
			v2, replay, e = s.CraftPrimer567(ctx, 1, tc.output, tc.route, "one-craft", rule, eq.Item)
			if e != nil || !replay || v2.Item.ID != v.Item.ID {
				t.Fatal("restart duplicate", v2, replay, e)
			}
			var count int
			ck(s.db.QueryRow("SELECT count(*) FROM items WHERE character_id=1 AND origin='primer-craft:one-craft' AND template=?", tc.output).Scan(&count))
			if count != 1 {
				t.Fatal("craft duplicate count", count)
			}
		})
	}
}
