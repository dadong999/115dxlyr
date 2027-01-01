package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

func TestAbyssScaleShopPackets(t *testing.T) {
	ctx := t.Context()
	store, _ := cnMailboxFixture(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	role, err := store.Create(ctx, "Abyss", 0, make([]byte, 12))
	check(err)
	q, err := characters.DecodeShopPurchaseCountQuery([]byte{0xee, 0xe7, 0xf5, 5, 0, 0, 0, 0})
	check(err)
	if !isAbyssScaleShopQuery(q.ItemID) || isAbyssScaleShopQuery(400001265) {
		t.Fatal("shop query", q.ItemID)
	}
	verify := func(query bool, n uint32) {
		t.Helper()
		var got []byte
		send := func(kind byte, cmd uint16, body []byte) error {
			if query && (kind != 1 || cmd != 707) || !query && (kind != 0 || cmd != 1569) {
				t.Fatal(kind, cmd)
			}
			got = body
			return nil
		}
		if !sendAbyssScaleCounts(store, role.ID, query, send, func(map[string]any) {}) {
			t.Fatal("count send")
		}
		want := make([]byte, 37)
		want[0] = 1
		want[1] = 1
		binary.LittleEndian.PutUint32(want[5:], characters.AbyssScaleBox)
		binary.LittleEndian.PutUint32(want[9:], n)
		if !query {
			want = want[1:]
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("invalid count packet %x", got)
		}
	}
	verify(true, 0)
	body, err := hex.DecodeString("ffe89d0001000000b6e3f505eee7f50507f5010000000000")
	check(err)
	req, err := characters.DecodeBuyRequest(body)
	check(err)
	_, err = store.CollectGold(ctx, role.ID, "start", 10000)
	check(err)
	_, _, err = store.BuyItem(ctx, role.ID, "shop", req, 10000, 0, true, 0, 65, 120)
	check(err)
	verify(false, 1)
	verify(true, 1)
}

func TestAbyssScaleShopSource(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		path = filepath.Join("..", "..", "catalogs", "cn-permanent", "scripts-conquest.db")
		if _, err := os.Stat(path); os.IsNotExist(err) {
			t.Skip("requires CN script cache")
		}
	}
	a, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.SetPermanentItems(true)
	shops, err := catalog.LoadShops(filepath.Join(filepath.Dir(path), "shops.json"), a.Snapshot().Checksum)
	if err != nil {
		t.Fatal(err)
	}
	item, err := shops.Item(100000694, 100001774, 501, characters.AbyssScaleBox)
	if err != nil || !item.Stackable || item.Price != 10000 || item.MinimumLevel != 95 {
		t.Fatal(item, err)
	}
	script, err := catalog.ReadScript(a, item.Script)
	if err != nil {
		t.Fatal(err)
	}
	limit := catalog.SectionTokens(script, "[purchase limit]")
	if len(limit) != 3 || limit[0].Text != "character" || limit[1].Text != "accumulate" || limit[2].Type != 0 || limit[2].Value != int32(characters.AbyssScaleLimit) {
		t.Fatal(limit)
	}
}
