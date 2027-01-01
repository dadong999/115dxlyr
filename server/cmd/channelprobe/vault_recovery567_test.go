package main

import (
	"bytes"
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFiniteVaultRecoveryActualC44_567(t *testing.T) {
	cache := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if cache == "" {
		t.Skip("actual PVF cache required")
	}
	ck := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	a, e := pvf.OpenScriptCache(cache)
	ck(e)
	defer a.Close()
	tickets, e := catalog.ImportUpgradeTicketCatalog(a)
	ck(e)
	vaultRule, e := catalog.ImportAccountVault(a)
	ck(e)
	body, e := hex.DecodeString("03000c8b1a00003f9928000000000000")
	ck(e)
	alt, e := hex.DecodeString("03000c5b6900003f9928000000000000")
	ck(e)
	rule, ok := finiteRecoveryCandidate567(body, tickets.StackableDef)
	if !ok || rule.Template != 2660671 || rule.Group != 2 || rule.CooldownMS != 10000 || rule.MinimumLevel != 1 {
		t.Fatal("actual recovery script not supported", rule)
	}
	// The three real C44 unlimited auto buffs continue on their existing
	// specialist paths; no finite recovery parser may consume them.
	for _, id := range []uint32{490036340, 490026179, 490712777} {
		p := bytes.Clone(body)
		binary.LittleEndian.PutUint32(p[7:], id)
		if _, ok = finiteRecoveryCandidate567(p, tickets.StackableDef); ok {
			t.Fatal("unlimited routed into finite debit", id)
		}
	}
	path := filepath.Join(t.TempDir(), "recovery.sqlite")
	s, e := characters.Open(path, characters.Policy{InitialFatigue: 156})
	ck(e)
	defer s.Close()
	ctx := context.Background()
	ck(s.OpenGameplay(ctx))
	ck(s.OpenQuestsAndWallets(ctx))
	ck(s.OpenMail(ctx))
	var roles [3]characters.Role
	for i := range roles {
		roles[i], e = s.Create(ctx, fmt.Sprintf("Fixture%d", i), 0, make([]byte, 12))
		ck(e)
	}
	ck(s.Close())
	db, e := sql.Open("sqlite", path)
	ck(e)
	for i, r := range roles {
		account := "account-A"
		if i == 2 {
			account = "account-B"
		}
		_, e = db.Exec("UPDATE characters SET account=?,level=115 WHERE id=?", account, r.ID)
		ck(e)
	}
	ck(db.Close())
	open := func() *characters.Store {
		v, e := characters.Open(path)
		ck(e)
		v.ConfigureMigratedVaultCN(vaultRule, tickets.StackableDef)
		return v
	}
	s = open()
	defer s.Close()
	for _, r := range roles {
		_, e = s.AccountVault(ctx, r.ID, vaultRule, tickets.StackableDef)
		ck(e)
	}
	ck(s.Close())
	db, e = sql.Open("sqlite", path)
	ck(e)
	_, e = db.Exec("UPDATE account_vaults SET slots=240 WHERE account IN('account-A','account-B')")
	ck(e)
	raw := make([]byte, 212)
	binary.LittleEndian.PutUint16(raw, 3)
	binary.LittleEndian.PutUint32(raw[2:], 2660671)
	binary.LittleEndian.PutUint32(raw[6:], 980)
	_, e = db.Exec("INSERT INTO account_vault_items(account,slot,template,quantity,item_id,state) VALUES('account-A',3,2660671,980,0,?)", raw)
	ck(e)
	_, e = db.Exec("INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(?,3,2660671,1)", roles[0].ID)
	ck(e)
	rawBag := bytes.Clone(raw)
	binary.LittleEndian.PutUint32(rawBag[6:], 1)
	_, e = db.Exec("INSERT INTO account_vault_stack_state(character_id,space,slot,template,state) VALUES(?,0,3,2660671,?)", roles[0].ID, rawBag)
	ck(e)
	ck(db.Close())
	s = open()
	defer s.Close()
	use := func(i int, p []byte, key string, now time.Time, allowed bool) ([]entryPacket, error) {
		return nativeRecoveryPackets567(s, roles[i].ID, p, rule, key, allowed, now)
	}
	vaultCount := func(i int, want uint32) {
		v, e := s.VaultPage(ctx, roles[i].ID, 12)
		ck(e)
		for _, r := range v.Items {
			if r.Template == 2660671 {
				if r.Quantity != want || binary.LittleEndian.Uint32(r.State[6:]) != want {
					t.Fatal("vault count", r.Quantity)
				}
				return
			}
		}
		if want != 0 {
			t.Fatal("vault stack missing")
		}
	}
	bagCount := func(want uint32) {
		rows, e := s.Items(ctx, roles[0].ID)
		ck(e)
		for _, r := range rows {
			if r.Space == 0 && r.Slot == 3 {
				if r.Quantity != want {
					t.Fatal("bag count", r.Quantity)
				}
				return
			}
		}
		if want != 0 {
			t.Fatal("bag stack missing")
		}
	}
	now := time.Unix(1798795912, 0)
	for _, f := range []struct {
		i       int
		allowed bool
	}{{2, true}, {0, false}} {
		if _, e = use(f.i, body, "bad", now, f.allowed); e == nil {
			t.Fatal("illegal recovery allowed", f)
		}
	}
	vaultCount(0, 980)
	bagCount(1)
	packets, e := use(0, body, "capture101", now, true)
	ck(e)
	if len(packets) != 3 || packets[0].ID != 44 || len(packets[0].Body) != 32 || !bytes.Equal(packets[0].Body[1:12], body[:11]) || packets[1].ID != 14 || packets[1].Body[0] != 12 || binary.LittleEndian.Uint32(packets[1].Body[9:]) != 979 || packets[2].ID != 13 || packets[2].Body[0] != 12 {
		t.Fatal("incorrect native recovery response")
	}
	vaultCount(0, 979)
	vaultCount(1, 979)
	bagCount(1)
	// Replays do not spend again; the other real captured request is not
	// allowed inside the authored group cooldown, but succeeds after 10s.
	_, e = use(0, body, "capture101", now.Add(time.Second), true)
	ck(e)
	if _, e = use(0, alt, "too-fast", now.Add(time.Second), true); e == nil {
		t.Fatal("cooldown bypass")
	}
	if _, e = use(0, alt, "capture101", now.Add(15*time.Second), true); e == nil {
		t.Fatal("conflicting replay accepted")
	}
	vaultCount(0, 979)
	bagCount(1)
	ck(s.Close())
	s = open()
	defer s.Close()
	if _, e = use(0, alt, "too-fast-relogin", now.Add(time.Second), true); e == nil {
		t.Fatal("cooldown lost on reopen")
	}
	_, e = use(0, alt, "capture158", now.Add(18*time.Second), true)
	ck(e)
	vaultCount(0, 978)
	bagCount(1)
	bag := bytes.Clone(body)
	bag[2] = 0
	if _, e = use(0, bag, "bag-cooldown", now.Add(19*time.Second), true); e == nil {
		t.Fatal("bag bypassed vault shared cooldown")
	}
	_, e = use(0, bag, "bag-finite", now.Add(30*time.Second), true)
	ck(e)
	bagCount(0)
	vaultCount(0, 978)
	vaultCount(2, 0)
	// A different role can use the shared actual account stack, but owns its
	// own cooldown. Verify only it debits the common gold-vault row once.
	_, e = use(1, body, "other-role", now.Add(31*time.Second), true)
	ck(e)
	vaultCount(0, 977)
	vaultCount(1, 977)
	// Even corrupt imported records cannot cause a panic or silently debit
	// another account. Empty blobs are normally excluded by the DB CHECK;
	// deliberately bypass it only in this isolated test to prove the guard.
	for _, bad := range [][]byte{make([]byte, 212), {}} {
		ck(s.Close())
		db, e = sql.Open("sqlite", path)
		ck(e)
		_, e = db.Exec("PRAGMA ignore_check_constraints=ON")
		ck(e)
		_, e = db.Exec("INSERT INTO account_vault_items(account,slot,template,quantity,item_id,state) VALUES('account-B',3,2660671,1,0,?) ON CONFLICT(account,slot) DO UPDATE SET state=excluded.state", bad)
		ck(e)
		ck(db.Close())
		s = open()
		defer s.Close()
		if _, e = use(2, body, "corrupt", now.Add(time.Minute), true); e == nil {
			t.Fatal("malformed account vault accepted")
		}
	}

}
