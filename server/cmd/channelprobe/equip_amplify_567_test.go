package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
)

// Actual 2027-01-01 15:38 C205 from client 56.7.15.0, with only an isolated
// fixture character/database; no real save is copied or mutated.
func TestInvest567GoldenBookActualCachePreservesImportedState(t *testing.T) {
	cache := os.Getenv("DNF_AMPLIFY_SCRIPT_CACHE")
	if cache == "" {
		t.Skip("DNF_AMPLIFY_SCRIPT_CACHE not set")
	}
	archive, err := pvf.OpenScriptCache(cache)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	amp, err := catalog.ImportAmplification(archive)
	if err != nil {
		t.Fatal(err)
	}
	book, ok, err := amp.Find(490720233)
	if err != nil || !ok || book.Kind != catalog.AmplifyKindRandom || book.Option != "[all]" || book.Count != 1 {
		t.Fatalf("book: %+v %v %v", book, ok, err)
	}
	script, err := amp.BookScript(490720233)
	if err != nil {
		t.Fatal(err)
	}
	wantLevels := []catalog.AmplifyLevel{{Level: 3, Weight: 40}, {Level: 4, Weight: 30}, {Level: 5, Weight: 20}, {Level: 6, Weight: 10}}
	levels, err := catalog.RandomLevels(script)
	if err != nil || !reflect.DeepEqual(levels, wantLevels) {
		t.Fatalf("PVF random: %v %v", levels, err)
	}
	rarity, _, err := amp.RequireAmplifiable(114020375, 3)
	option, optionErr := amp.Option(3)
	if err != nil || optionErr != nil || option != "[physical attack]" {
		t.Fatalf("PVF target=%s option=%s %v %v", rarity, option, err, optionErr)
	}
	expectedInitial, err := amp.InitialValue(3, rarity)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("PVF book490720233 count1 levels=%v target114020375 rarity=%s option3=%s initial=%d", levels, rarity, option, expectedInitial)
	savedPermanent := permanentItems
	permanentItems = true
	defer func() { permanentItems = savedPermanent }()
	plain, err := hex.DecodeString("0000000002090017d0cb064400e9cb3f1d030000000000000000000000000000")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, level := range []byte{3, 4, 5, 6} {
		t.Run(string(rune('0'+level)), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "amp.sqlite")
			store, err := characters.Open(path, characters.Policy{InitialFatigue: 156})
			if err != nil {
				t.Fatal(err)
			}
			if err = store.OpenGameplay(ctx); err != nil {
				t.Fatal(err)
			}
			if err = store.Close(); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			target, err := db.Exec(`INSERT INTO items(character_id,space,slot,template,durability,origin) VALUES(2,0,9,114020375,48,'test:stage77-book')`)
			if err != nil {
				t.Fatal(err)
			}
			id, err := target.LastInsertId()
			if err != nil {
				t.Fatal(err)
			}
			raw := make([]byte, 212)
			// 6:10 mirrors the user's actual 999999998 imported metadata.
			// Fixture also exercises stale embedded slot/durability after a move.
			binary.LittleEndian.PutUint16(raw[0:2], 9)
			if level == 6 {
				binary.LittleEndian.PutUint16(raw[0:2], 17)
			}
			binary.LittleEndian.PutUint32(raw[2:6], 114020375)
			binary.LittleEndian.PutUint32(raw[6:10], 999999998)
			raw[10] = 0xa0
			binary.LittleEndian.PutUint16(raw[11:13], 48)
			if level == 6 {
				binary.LittleEndian.PutUint16(raw[11:13], 45)
			}
			binary.LittleEndian.PutUint32(raw[14:18], 1234)
			raw[18] = 2
			// Expiration/forge/stateExt/seal and other opaque bytes deliberately nonzero.
			raw[56] = 118
			raw[87] = 8
			raw[121] = 17
			raw[148] = 42
			raw[208] = 4
			raw[211] = 9
			_, err = db.Exec(`INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,2,?,'fixture')`, id, raw)
			if err != nil {
				t.Fatal(err)
			}
			_, err = db.Exec(`INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(2,68,490720233,11)`)
			if err != nil {
				t.Fatal(err)
			}
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
			store, err = characters.Open(path, characters.Policy{InitialFatigue: 156})
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			// Stale raw snapshot must fail before source consumption; no weakened CAS.
			stale := append([]byte(nil), raw...)
			stale[148] ^= 1
			afterStale := append([]byte(nil), stale...)
			afterStale[19] = 3
			hash := sha256.Sum256(plain)
			c := characters.EnhanceCommit{CharacterID: 2, OperationKey: "stale", RequestHash: hash[:], TargetItemID: id, TargetTemplate: 114020375, TargetSpace: 0, TargetSlot: 9, TargetBefore: stale, TargetAfter: afterStale, SourceSlot: 68, SourceTemplate: 490720233, SourceBefore: 11, SourceAfter: 10, Response: make([]byte, 32)}
			if _, err = store.CommitEnhanceOnce(ctx, c); err == nil {
				t.Fatal("stale opaque metadata accepted")
			}
			// A genuine mutation that changes unrelated equipment bytes must also fail.
			c.TargetBefore = raw
			if _, err = store.CommitEnhanceOnce(ctx, c); err == nil {
				t.Fatal("unrelated equipment mutation accepted")
			}
			items, err := store.Items(ctx, 2)
			if err != nil {
				t.Fatal(err)
			}
			source, _ := findSlotItem(items, 0, 68)
			targetBefore, _ := findSlotItem(items, 0, 9)
			if source.Quantity != 11 || !bytes.Equal(targetBefore.State, raw) {
				t.Fatal("refusal modified fixture")
			}
			invalid := append([]byte(nil), plain...)
			invalid[17] = 5
			if out := processInvest205(ctx, store, &amp, 2, invalid, 485, nil); out.Committed {
				t.Fatal("illegal option accepted")
			}
			out := processInvest205(ctx, store, &amp, 2, plain, 485, func(got []catalog.AmplifyLevel) (byte, error) {
				if !reflect.DeepEqual(got, wantLevels) {
					t.Fatalf("roller did not receive actual PVF weights: %v", got)
				}
				return level, nil
			})
			if !out.Committed || out.Replayed || out.Remaining != 10 || out.Growth.Reinforcement != level || out.Growth.AmplifyType != 3 || out.Growth.AmplifyValue != expectedInitial {
				t.Fatalf("C205 actual book: %+v", out)
			}
			if len(out.Response) != 32 || out.Response[0] != 1 || out.Response[1] != 2 || out.Response[17] != level {
				t.Fatalf("C205 response %x", out.Response)
			}
			want := append([]byte(nil), raw...)
			want[10] = (want[10] & 0xe0) | level
			want[19] = 3
			binary.LittleEndian.PutUint16(want[20:22], expectedInitial)
			items, err = store.Items(ctx, 2)
			if err != nil {
				t.Fatal(err)
			}
			source, _ = findSlotItem(items, 0, 68)
			targetAfter, _ := findSlotItem(items, 0, 9)
			if source.Quantity != 10 || !bytes.Equal(want, targetAfter.State) {
				t.Fatalf("atomic book/result mismatch quantity=%d state=%x", source.Quantity, targetAfter.State)
			}
			projected := gamewire.StoredItemRecord(targetAfter)
			if binary.LittleEndian.Uint16(projected[0:2]) != 9 || binary.LittleEndian.Uint16(projected[11:13]) != 48 || binary.LittleEndian.Uint32(projected[6:10]) != 999999998 {
				t.Fatalf("live projection mismatch %x", projected[:22])
			}
			retry := processInvest205(ctx, store, &amp, 2, plain, 485, nil)
			if !retry.Committed || !retry.Replayed || !bytes.Equal(retry.Response, out.Response) {
				t.Fatalf("C205 replay %+v", retry)
			}
			fresh := processInvest205(ctx, store, &amp, 2, plain, 490, nil)
			if fresh.Committed {
				t.Fatal("same selected stat on already amplified target accepted")
			}
			items, err = store.Items(ctx, 2)
			if err != nil {
				t.Fatal(err)
			}
			source, _ = findSlotItem(items, 0, 68)
			targetAfter, _ = findSlotItem(items, 0, 9)
			if source.Quantity != 10 || !bytes.Equal(want, targetAfter.State) {
				t.Fatal("replay/refusal consumed or modified equipment")
			}
		})
	}
}
