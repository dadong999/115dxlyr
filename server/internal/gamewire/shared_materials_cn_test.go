package gamewire

import (
	"bytes"
	"encoding/binary"
	"testing"

	"dnflocal/internal/characters"
)

func TestSharedMaterialListCN(t *testing.T) {
	want := []uint32{3033, 3034, 3035, 3036, 3037, 3262, 10100115, 10100116, 10099773, 10099774, 10099775, 10158124, 10361512, 10361513, 10361514, 10361515, 10361516}
	balances := characters.MaterialBalancesCN{2: 4, 4: 56331, 6: 17, 7: 13, 16: 2}
	data := SharedMaterialListCN(balances)
	if packed, ok, err := PackNotificationCN(0, 13, data); err != nil || !ok || len(packed) >= len(data) {
		t.Fatal("CN sidebar compression", ok, err)
	}
	if len(data) != 3+17*212 || !bytes.Equal(data[:3], []byte{36, 17, 0}) {
		t.Fatal(len(data), data[:3])
	}
	le := binary.LittleEndian
	for i, id := range want {
		r := data[3+i*212 : 3+(i+1)*212]
		if le.Uint16(r) != uint16(363+i) || le.Uint32(r[2:]) != id || le.Uint32(r[6:]) != balances[i] || !bytes.Equal(r[10:], make([]byte, 202)) {
			t.Fatalf("row %d: %x", i, r[:12])
		}
	}
	ordinary := StoredItemRecord(characters.Item{Template: 10404330, Slot: 121, Quantity: 2})
	cube := StoredItemRecord(characters.Item{Template: 3037, Slot: 367, Quantity: 56331})
	for _, restore := range []bool{false, true} {
		if !bytes.Equal(ItemList(0, []ItemRecord{cube, ordinary, EmptyItemRecord(379)}, restore), ItemList(0, []ItemRecord{ordinary}, restore)) {
			t.Fatal("sidebar item in ordinary bag")
		}
	}
}

func TestAccountInventoryListCN(t *testing.T) {
	items := []characters.AccountInventoryItemCN{
		{Slot: 0, Template: 10415190, Quantity: 10249},
		{Slot: 1, Template: 10415191, Quantity: 79999},
	}
	data := AccountInventoryListCN(items)
	if len(data) != 3+2*212 || !bytes.Equal(data[:3], []byte{44, 2, 0}) {
		t.Fatalf("header %d %x", len(data), data[:3])
	}
	le := binary.LittleEndian
	for i, it := range items {
		r := data[3+i*212 : 3+(i+1)*212]
		if le.Uint16(r) != it.Slot || le.Uint32(r[2:]) != it.Template || le.Uint32(r[6:]) != it.Quantity || !bytes.Equal(r[10:], make([]byte, 202)) {
			t.Fatalf("row %d: %x", i, r[:12])
		}
	}
	if empty := AccountInventoryListCN(nil); len(empty) != 3 || !bytes.Equal(empty, []byte{44, 0, 0}) {
		t.Fatalf("empty %x", empty)
	}
}
