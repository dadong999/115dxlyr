package main

import (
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
)

func TestPrimerTransformActualC2381_567(t *testing.T) {
	configureOathFameTest567(t)
	a := openArmoryTestCatalog(t)
	a.eventDiscount = true
	arc, e := pvf.OpenScriptCache(os.Getenv("DNF_TEST_SCRIPT_CACHE"))
	if e != nil {
		t.Fatal(e)
	}
	defer arc.Close()
	season, e := catalog.LoadOathSeason567(arc)
	if e != nil {
		t.Fatal(e)
	}
	mist, e := a.equipment.SeasonMistOaths()
	if e != nil {
		t.Fatal(e)
	}
	if mist[100] != 100610096 {
		t.Fatal("actual mist map", mist)
	}
	ck := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	body, e := hex.DecodeString("34010000000331003030ff0500000000ffffffff01000000032600bd01fc0500000000ffffffff032700e056ff0500000000ffffffff032800e056ff0500000000ffffffff032900bc01fc0500000000ffffffff032a00bc01fc0500000000ffffffff032b00bc01fc0500000000ffffffff032c00bc01fc0500000000ffffffff032d00bc01fc0500000000ffffffff032e00bc01fc0500000000ffffffff032f00bc01fc0500000000ffffffff033000b801fc0500000000ffffffff000000")
	ck(e)
	req, e := parsePrimer567(body)
	ck(e)
	if len(req.rows) != 12 || req.rows[49].item != 100610096 {
		t.Fatal("captured body")
	}
	path := filepath.Join(t.TempDir(), "primer.db")
	s, e := characters.Open(path, characters.Policy{InitialFatigue: 156})
	ck(e)
	defer s.Close()
	ctx := t.Context()
	for _, open := range []func(context.Context) error{s.OpenGameplay, s.OpenQuestsAndWallets, s.OpenMail, s.OpenAdmin} {
		ck(open(ctx))
	}
	r, e := s.Create(ctx, "Fixture", 0, make([]byte, 12))
	ck(e)
	r.Level = 115
	originals := map[uint16]characters.Item{}
	for slot := uint16(38); slot <= 49; slot++ {
		id := uint32(100401606)
		if slot >= 46 {
			id = 100401607
		}
		if slot == 49 {
			id = 100610079
		}
		originals[slot] = wearArmoryTest(t, s, r.ID, slot, id)
	}
	_, e = s.CollectGold(ctx, r.ID, "gold", 1000000)
	ck(e)
	stock := []characters.ArmoryCredit{{Template: 100401597, Count: 1, Maximum: 99}, {Template: 100620000, Count: 2, Maximum: 99}, {Template: 100401596, Count: 7, Maximum: 99}, {Template: 100401592, Count: 51, Maximum: 99}, {Template: 100610079, Count: 1, Maximum: 1}}
	_, _, e = s.Armory(ctx, r.ID, stock)
	ck(e)
	ck(s.Close())
	db, e := sql.Open("sqlite", path)
	ck(e)
	_, e = db.Exec("UPDATE characters SET level=115,account='local-stage1' WHERE id=?", r.ID)
	ck(e)
	for slot, it := range originals {
		raw := make([]byte, 212)
		binary.LittleEndian.PutUint16(raw, slot)
		binary.LittleEndian.PutUint32(raw[2:], it.Template)
		binary.LittleEndian.PutUint16(raw[11:], it.Durability)
		if slot <= 45 {
			raw[197] = 3
		}
		raw[123] = 0x10
		_, e = db.Exec("INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,'fixture') ON CONFLICT(item_id) DO UPDATE SET state=excluded.state", it.ID, r.ID, raw)
		ck(e)
	}
	ck(db.Close())
	s, e = characters.Open(path)
	ck(e)
	defer s.Close()
	ck(s.PrepareEventAccountInventory567(ctx, r.ID))
	_, e = s.GrantBagItem(ctx, r.ID, "native", 10415191, 352600, 999999999, "[material]")
	ck(e)
	// Configure the account XP using exact PVF maximum, on isolated fixture only.
	ck(s.Close())
	db, e = sql.Open("sqlite", path)
	ck(e)
	_, e = db.Exec("CREATE TABLE IF NOT EXISTS account_oath_xp567(account TEXT,season INTEGER,source INTEGER,total INTEGER,week INTEGER,uses INTEGER,weekly INTEGER,source_type INTEGER DEFAULT 6,PRIMARY KEY(account,season,source))")
	ck(e)
	_, e = db.Exec("INSERT INTO account_oath_xp567 VALUES('local-stage1',1,400002339,?,0,1,1,6)", season.MaximumXP())
	ck(e)
	ck(db.Close())
	s, e = characters.Open(path)
	ck(e)
	defer s.Close()
	verify := func() {
		rows, e := s.Items(ctx, r.ID)
		ck(e)
		for slot, target := range req.rows {
			found, ok := findSlotItem(rows, 3, slot)
			if !ok || found.Template != target.item {
				t.Fatalf("slot %d got %d want %d", slot, found.Template, target.item)
			}
		}
		if got := oathSetPoints567(rows, 115); got != 1670 {
			t.Fatalf("actual preview points %d want 1670", got)
		}
		for slot, old := range originals {
			for _, it := range rows {
				if it.ID == old.ID {
					t.Fatalf("old equipment slot %d duplicated physical instance", slot)
				}
			}
		}
		gold, e := s.Gold(ctx, r.ID)
		ck(e)
		if gold != 762000 {
			t.Fatal("gold", gold)
		}
		journal, _, e := s.Armory(ctx, r.ID, a.initial)
		ck(e)
		counts := map[uint32]uint32{}
		for _, j := range journal {
			counts[j.Template] = j.Count
		}
		if counts[100401597] != 0 || counts[100620000] != 0 || counts[100401596] != 0 || counts[100401592] != 50 || counts[100610079] != 1 || counts[100401606] != 8 || counts[100401607] != 3 {
			t.Fatal("journal double allocation", counts)
		}
		event, _, e := s.EventAccountInventory567(ctx, r.ID)
		ck(e)
		for _, it := range event {
			if it.Template == 10415191 && it.Quantity == 355000 {
				return
			}
		}
		t.Fatal("missing 2400 native refund", event)
	}
	if ack, e := a.changePrimer567(s, r, "actual", body, season, true, false); e != nil || ack[0] != 1 {
		t.Fatal(fmt.Sprintf("%x", ack), e)
	}
	verify()
	if ack, e := a.changePrimer567(s, r, "actual", body, season, true, false); e != nil || ack[0] != 1 {
		t.Fatal("replay", e)
	}
	verify()
	// The same final equipment page under another seq must not charge again.
	if ack, e := a.changePrimer567(s, r, "same-page", body, season, true, false); e != nil || ack[0] != 1 {
		t.Fatal("identical page", e)
	}
	verify()
	ck(s.Close())
	s, e = characters.Open(path)
	ck(e)
	defer s.Close()
	verify()
	// A source-ineligible request must fail without mutating the persisted
	// inventory, gold, stock or refunded amount.
	bogus := append([]byte(nil), body...)
	binary.LittleEndian.PutUint32(bogus[24+3:], 100401607) // rarity8 does not fit slot38
	if _, e = a.changePrimer567(s, r, "invalid", bogus, season, true, false); e == nil {
		t.Fatal("invalid source accepted")
	}
	verify()
	// Exchange back to same-grade named oath: consume its one actual journal
	// registration, retire the season-generated mist; switching back restores
	// the ordinary registration exactly once and never puts either in a bag.
	golden := append([]byte(nil), body...)
	binary.LittleEndian.PutUint32(golden[8:], 100610079)
	if ack, e := a.changePrimer567(s, r, "golden", golden, season, true, false); e != nil || ack[0] != 1 {
		t.Fatal("switch golden", e)
	}
	checkOath := func(wanted uint32, goldWant uint32, stockWant uint32) {
		rows, e := s.Items(ctx, r.ID)
		ck(e)
		row, ok := findSlotItem(rows, 3, 49)
		if !ok || row.Template != wanted {
			t.Fatal("incorrect oath", row)
		}
		for _, it := range rows {
			if it.Space == 0 && (it.Template == 100610079 || it.Template == 100610096) {
				t.Fatal("duplicate physical oath", it)
			}
		}
		journal, _, e := s.Armory(ctx, r.ID, a.initial)
		ck(e)
		var named uint32
		for _, j := range journal {
			if j.Template == 100610096 && j.Count != 0 {
				t.Fatal("virtual mist journal credit")
			}
			if j.Template == 100610079 {
				named = j.Count
			}
		}
		if named != stockWant {
			t.Fatal("named stock", named)
		}
		g, e := s.Gold(ctx, r.ID)
		ck(e)
		if g != goldWant {
			t.Fatal("gold", g)
		}
	}
	checkOath(100610079, 727000, 0)
	if ack, e := a.changePrimer567(s, r, "mist-again", body, season, true, false); e != nil || ack[0] != 1 {
		t.Fatal("switch mist", e)
	}
	checkOath(100610096, 727000, 1)
	if ack, e := a.changePrimer567(s, r, "mist-again", body, season, true, false); e != nil || ack[0] != 1 {
		t.Fatal("replay mist", e)
	}
	checkOath(100610096, 727000, 1)

}

func TestPrimerMistRatingRules567(t *testing.T) {
	configureOathFameTest567(t)
	a := openArmoryTestCatalog(t)
	mist, e := a.equipment.SeasonMistOaths()
	if e != nil {
		t.Fatal(e)
	}
	awake, e := catalog.LoadEquipmentAwaken567()
	if e != nil {
		t.Fatal(e)
	}
	// Actual native named oath points: 265 < 655, 655 == 655,
	// 655 > lower-tier mist 455. Selected higher/equal named must retain
	// its identity and debit its actual stock; lower selects only mist.
	for _, tc := range []struct {
		level, item, target uint32
		stock               bool
	}{{100, 100610044, 100610096, false}, {100, 100610079, 100610079, true}, {80, 100610079, 100610079, true}} {
		req := primerRequest567{group: 1, rows: map[uint16]primerRow567{49: {space: 3, slot: 49, item: tc.item}}}
		p, e := a.planPrimer567(req, nil, map[uint32]uint32{tc.item: 1}, map[uint32]bool{}, 115, tc.level, mist, awake)
		if e != nil || len(p.Creates) != 1 || p.Creates[0].Item.Template != tc.target || p.Creates[0].Stock != tc.stock {
			t.Fatal(tc, p, e)
		}
	}
	// No higher virtual tier may be equipped below its account level.
	req := primerRequest567{group: 1, rows: map[uint16]primerRow567{49: {space: 3, slot: 49, item: 100610096}}}
	if _, e = a.planPrimer567(req, nil, map[uint32]uint32{}, map[uint32]bool{}, 115, 80, mist, awake); e == nil {
		t.Fatal("unearned mist tier")
	}
}

func TestPrimerTuneInheritance567(t *testing.T) {
	configureOathFameTest567(t)
	a := openArmoryTestCatalog(t)
	mist, e := a.equipment.SeasonMistOaths()
	if e != nil {
		t.Fatal(e)
	}
	awake, e := catalog.LoadEquipmentAwaken567()
	if e != nil {
		t.Fatal(e)
	}
	makeItem := func(id int64, slot uint16, space byte, template uint32, tune byte) characters.Item {
		raw := make([]byte, 212)
		binary.LittleEndian.PutUint16(raw, slot)
		binary.LittleEndian.PutUint32(raw[2:], template)
		raw[197] = tune
		return characters.Item{ID: id, Space: space, Slot: slot, Template: template, State: raw}
	}
	epic := uint32(100401606)
	other := uint32(100401602)
	lower := uint32(100401596)
	for _, id := range []uint32{epic, other} {
		def, ok := a.equipment.Item(id)
		if !ok || armoryValue(def, "[rarity]") != 4 {
			t.Fatal("not verified epic", id)
		}
	}
	// Same-slot, cross-slot, and when the only incoming piece is already tuned.
	for _, tc := range []struct {
		name   string
		rows   map[uint16]primerRow567
		items  []characters.Item
		slot   uint16
		tune   byte
		refund uint32
	}{
		{"same", map[uint16]primerRow567{38: {space: 3, slot: 38, item: other}}, []characters.Item{makeItem(1, 38, 3, epic, 3)}, 38, 3, 0},
		{"cross", map[uint16]primerRow567{38: {space: 3, slot: 38, item: lower}, 39: {space: 3, slot: 39, item: other}}, []characters.Item{makeItem(1, 38, 3, epic, 3), makeItem(2, 39, 3, lower, 0)}, 39, 3, 0},
		{"already-tuned", map[uint16]primerRow567{38: {space: 0, slot: 9, item: other}}, []characters.Item{makeItem(1, 38, 3, epic, 3), makeItem(2, 9, 0, other, 2)}, 38, 2, 300},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, e := a.planPrimer567(primerRequest567{group: 1, rows: tc.rows}, tc.items, map[uint32]uint32{other: 1, lower: 1}, map[uint32]bool{9: true}, 115, 100, mist, awake)
			if e != nil || p.Refunds[10415191] != tc.refund {
				t.Fatal(p, e)
			}
			found := false
			for _, v := range p.Creates {
				if v.Item.Slot == tc.slot {
					found = v.Item.State[197] == tc.tune
				}
			}
			for _, v := range p.Moves {
				if v.Destination.Slot == tc.slot && v.Destination.Space == 3 {
					found = v.Destination.State[197] == tc.tune
				}
			}
			if !found {
				t.Fatal("incorrect retained target tune", p)
			}
			retired := false
			for _, v := range p.Returns {
				if v.Source.ID == 1 {
					retired = true
				}
			}
			if !retired {
				t.Fatal("old tune source remains physical")
			}
		})
	}
}
