package main

import (
	"encoding/binary"
	"path/filepath"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

func TestCharacterPassNativeDispatch567(t *testing.T) {
	ctx := t.Context()
	store, e := characters.Open(filepath.Join(t.TempDir(), "store.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	if e = store.OpenGameplay(ctx); e != nil {
		t.Fatal(e)
	}
	if e = store.OpenPass567(ctx); e != nil {
		t.Fatal(e)
	}
	opts := make([]byte, 12)
	opts[4] = 255
	opts[6] = 1
	first, e := store.Create(ctx, "Other", 0, opts)
	if e != nil {
		t.Fatal(e)
	}
	target, e := store.Create(ctx, "Breaker", 17, opts)
	if e != nil {
		t.Fatal(e)
	}
	p := &characters.PassPlan567{CharacterPass567: catalog.CharacterPass567{ID: 802, Job: 17, Growth: 1, MinLevel: 1, Daily: []catalog.PassMission567{{ID: 1, Goal: 1}, {ID: 5, Goal: 1}, {ID: 11, Goal: 1}, {ID: 18, Goal: 1}}, Weekly: []catalog.PassMission567{{ID: 1, Goal: 1}, {ID: 3, Goal: 1}, {ID: 4, Goal: 1}, {ID: 5, Goal: 1}, {ID: 6, Goal: 1}, {ID: 19, Goal: 1}}}}
	for i := range p.LevelExp {
		p.LevelExp[i] = uint32(i * 500)
	}
	plans := map[uint32]*characters.PassPlan567{802: p}
	body := make([]byte, 16)
	binary.LittleEndian.PutUint32(body, 802)
	binary.LittleEndian.PutUint32(body[4:], 1)
	type packet struct {
		k  byte
		op uint16
		b  []byte
	}
	var packets []packet
	send := func(k byte, op uint16, b []byte) error {
		packets = append(packets, packet{k, op, append([]byte(nil), b...)})
		return nil
	}
	bind := func(slot uint16, ready bool) {
		t.Helper()
		packets = nil
		binary.LittleEndian.PutUint32(body[8:], uint32(slot))
		handled, e := handleNativePassBind567(store, plans, body, ready, send, nil)
		if e != nil || !handled {
			t.Fatal(handled, e)
		}
	}
	for _, c := range []struct {
		slot  uint16
		ready bool
	}{{first.Slot, true}, {target.Slot, false}} {
		bind(c.slot, c.ready)
		if len(packets) != 1 || packets[0].op != 681 || packets[0].b[0] != 0 {
			t.Fatal("failure callback", packets)
		}
		ok, e := store.CharacterPassUnbound567(ctx, "local-stage1", 802)
		if e != nil || !ok {
			t.Fatal(ok, e)
		}
	}
	for i := 0; i < 2; i++ {
		bind(target.Slot, true)
		if len(packets) != 2 || packets[0].op != 2096 || packets[0].k != 0 || len(packets[0].b) != 1978 || binary.LittleEndian.Uint32(packets[0].b[23:]) != uint32(target.Slot) {
			t.Fatal("native bound profile first")
		}
		ack := packets[1]
		if ack.op != 681 || ack.k != 1 || len(ack.b) != 48 || ack.b[0] != 1 || binary.LittleEndian.Uint32(ack.b[1:]) != 802 || binary.LittleEndian.Uint32(ack.b[5:]) != 1 || binary.LittleEndian.Uint32(ack.b[9:]) != uint32(target.Slot) {
			t.Fatal("wrong success callback", ack)
		}
	}
	st, slot, e := store.NativePassProfile567(ctx, p)
	if e != nil || slot != target.Slot || st != (characters.PassState567{Role: target.ID}) {
		t.Fatal(st, slot, e)
	}
	packets = nil
	if e = syncUnboundCharacterPass567(store, plans, send, nil); e != nil {
		t.Fatal(e)
	}
	if len(packets) != 1 || packets[0].op != 2096 || binary.LittleEndian.Uint32(packets[0].b[23:]) != uint32(target.Slot) {
		t.Fatal("relogin lost authoritative binding")
	}
}
