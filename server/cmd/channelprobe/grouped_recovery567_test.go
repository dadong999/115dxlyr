package main

import (
	"bytes"
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGroupedFiniteRecoveryActualScripts567(t *testing.T) {
	base, event := os.Getenv("DNF_TEST_SCRIPT_CACHE"), os.Getenv("DNF_TEST_EVENT_EXCHANGE_567")
	if base == "" || event == "" {
		t.Skip("physical base and event source caches required")
	}
	ck := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	a, e := pvf.OpenScriptCache(base)
	ck(e)
	defer a.Close()
	a.SetPermanentItems(true)
	tickets, e := catalog.ImportUpgradeTicketCatalog(a)
	ck(e)
	vault, e := catalog.ImportAccountVault(a)
	ck(e)
	ev, e := pvf.OpenScriptCache(event)
	ck(e)
	defer ev.Close()
	rules, e := catalog.ImportEventExchange567(ev)
	ck(e)
	// The already validated native purchase-only suffix is removed by the
	// same registration path used in Stage87. Never reinterpret other costs.
	items := map[uint32]catalog.Item{}
	for _, id := range []uint32{490043860, 490044377} {
		it := rules.Items[id]
		_, e = catalog.EventExchangeMedicine567(it)
		ck(e)
		it.Source = catalog.EventExchangeUseScript567(it)
		items[id] = it
	}
	g := catalog.Gameplay{Items: map[uint32]catalog.Item{}}
	tickets.RegisterSeason567(&g, items, []uint32{490043860, 490044377})
	req := func(slot uint16, space byte, id uint32) []byte {
		p := make([]byte, 16)
		binary.LittleEndian.PutUint16(p, slot)
		p[2] = space
		binary.LittleEndian.PutUint32(p[7:], id)
		return p
	}
	activity, bag, bank := req(93, 0, 490043860), req(3, 0, 2660671), req(3, 12, 2660671)
	// Each native request independently identifies its own source, not a
	// guessed alternative stack. The actual shortcut UI groups these items.
	for _, p := range [][]byte{activity, bag, bank} {
		rule, ok := finiteRecoveryCandidate567(p, tickets.StackableDef)
		if !ok || rule.Group != 2 || rule.CooldownMS != 10000 {
			t.Fatal("native recovery item unsupported", p, rule)
		}
		it, _ := tickets.StackableDef(rule.Template)
		values := catalog.SectionTokens(it.Source, "[inventory quick slot group]")
		if len(values) != 1 || values[0].Value != 1 {
			t.Fatal("not native group 1", rule.Template, values)
		}
	}
	now := time.Unix(1798799900, 0)
	path := filepath.Join(t.TempDir(), "grouped.sqlite")
	s, e := characters.Open(path, characters.Policy{InitialFatigue: 156})
	ck(e)
	ctx := context.Background()
	ck(s.OpenGameplay(ctx))
	ck(s.OpenQuestsAndWallets(ctx))
	ck(s.OpenMail(ctx))
	role, e := s.Create(ctx, "GroupFixture", 0, make([]byte, 12))
	ck(e)
	ck(s.Close())
	db, e := sql.Open("sqlite", path)
	ck(e)
	_, e = db.Exec("UPDATE characters SET account='TestAccount', level=115 WHERE id=?", role.ID)
	ck(e)
	ck(db.Close())
	open := func() *characters.Store {
		v, e := characters.Open(path)
		ck(e)
		v.ConfigureMigratedVaultCN(vault, tickets.StackableDef)
		return v
	}
	s = open()
	_, e = s.AccountVault(ctx, role.ID, vault, tickets.StackableDef)
	ck(e)
	ck(s.Close())
	db, e = sql.Open("sqlite", path)
	ck(e)
	state := func(slot uint16, id, qty, deadline uint32) []byte {
		b := make([]byte, 212)
		binary.LittleEndian.PutUint16(b, slot)
		binary.LittleEndian.PutUint32(b[2:], id)
		binary.LittleEndian.PutUint32(b[6:], qty)
		binary.LittleEndian.PutUint32(b[56:], deadline)
		return b
	}
	expiry := uint32(now.Add(time.Hour).Unix())
	_, e = db.Exec("INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(?,93,490043860,10),(?,3,2660671,1),(?,94,490043860,1)", role.ID, role.ID, role.ID)
	ck(e)
	for _, p := range []struct {
		slot int
		id   int
		raw  []byte
	}{{93, 490043860, state(93, 490043860, 10, expiry)}, {94, 490043860, state(94, 490043860, 1, uint32(now.Add(-time.Hour).Unix()))}} {
		_, e = db.Exec("INSERT INTO account_vault_stack_state(character_id,space,slot,template,state) VALUES(?,0,?,?,?)", role.ID, p.slot, p.id, p.raw)
		ck(e)
	}
	_, e = db.Exec("UPDATE account_vaults SET slots=240 WHERE account='TestAccount'")
	ck(e)
	_, e = db.Exec("INSERT INTO account_vault_items(account,slot,template,quantity,item_id,state) VALUES('TestAccount',3,2660671,978,0,?)", state(3, 2660671, 978, 0))
	ck(e)
	ck(db.Close())
	s = open()
	defer s.Close()
	use := func(p []byte, key string, at time.Time) ([]entryPacket, error) {
		rule, ok := finiteRecoveryCandidate567(p, tickets.StackableDef)
		if !ok {
			t.Fatal("missing parsed rule")
		}
		return nativeRecoveryPackets567(s, role.ID, p, rule, key, true, at)
	}
	counts := func(act, ordinary, vaultqty uint32) {
		rows, e := s.Items(ctx, role.ID)
		ck(e)
		var a, b uint32
		for _, r := range rows {
			if r.Template == 490043860 && r.Slot == 93 {
				a = r.Quantity
			}
			if r.Template == 2660671 {
				b = r.Quantity
			}
		}
		v, e := s.VaultPage(ctx, role.ID, 12)
		ck(e)
		if a != act || b != ordinary || len(v.Items) != 1 || v.Items[0].Quantity != vaultqty {
			t.Fatal("wrong inventory quantities", a, b, v.Items)
		}
	}
	counts(10, 1, 978)
	if _, e = use(req(94, 0, 490043860), "expired", now); e == nil {
		t.Fatal("expired activity item used")
	}
	packets, e := use(activity, "activity", now)
	ck(e)
	counts(9, 1, 978)
	if len(packets) < 2 || packets[0].ID != 44 || !bytes.Equal(packets[0].Body[1:12], activity[:11]) || binary.LittleEndian.Uint32(packets[1].Body[9:]) != 9 || binary.LittleEndian.Uint32(packets[1].Body[59:]) != expiry {
		t.Fatal("activity source/expiry not preserved")
	}
	_, e = use(activity, "activity", now.Add(time.Second))
	ck(e)
	counts(9, 1, 978)
	if _, e = use(bag, "early", now.Add(time.Second)); e == nil {
		t.Fatal("ordinary bypassed activity group")
	}
	_, e = use(bag, "bag", now.Add(10*time.Second))
	ck(e)
	counts(9, 0, 978)
	_, e = use(bank, "vault", now.Add(20*time.Second))
	ck(e)
	counts(9, 0, 977)
	ck(s.Close())
	s = open()
	defer s.Close()
	counts(9, 0, 977)
}
