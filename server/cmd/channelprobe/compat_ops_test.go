package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"path/filepath"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

func TestCompatDispatchCoversAllMissingOpcodes(t *testing.T) {
	// complete request-opcode set from 修复/C#-Go协议玩法缺口清单.md plus 2425,
	// the sky exploration start that pairs with 2426/2427. 1499 and 2251 are
	// handled directly in main.go (internal/gamewire/ack_cn.go).
	ops := []uint16{
		527, 549, 593, 651, 654, 778, 795, 806, 857, 874, 1018, 1346,
		1539, 1592, 1635, 1719, 1720, 1722, 1725, 1737, 1739, 1740,
		1811, 1852, 1853, 1854, 1876, 1892, 1902, 1905, 1962, 1987, 1991,
		1992, 2008, 2009, 2013, 2014, 2065, 2069, 2070, 2072, 2074, 2075,
		2084, 2116, 2130, 2131, 2132, 2133, 2136, 2137, 2145, 2146, 2147,
		2173, 2188, 2192, 2193, 2200, 2201, 2257, 2258, 2259, 2282, 2283,
		2300, 2304, 2305, 2307, 2309, 2345, 2346, 2350, 2351, 2352, 2353,
		2363, 2364, 2368, 2381, 2387, 2408, 2409, 2415, 2425, 2426, 2427,
		2471, 2472, 2473, 2486,
	}
	for _, op := range ops {
		var sent []uint16
		env := compatOpEnv{
			op:    op,
			plain: nil,
			send: func(kind byte, id uint16, payload []byte) error {
				sent = append(sent, id)
				return nil
			},
			event: func(map[string]any) {},
		}
		handled, err := compatOpsDispatch(env)
		if !handled {
			t.Errorf("opcode %d not handled by compat layer", op)
		}
		if err != nil {
			t.Errorf("opcode %d returned error: %v", op, err)
		}
	}
}

func TestCompatCubeContractPersistsAndReplies(t *testing.T) {
	ctx := context.Background()
	store, err := characters.Open(filepath.Join(t.TempDir(), "compat.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	role := &characters.Role{ID: 4242}
	var replies []struct {
		kind byte
		id   uint16
		body []byte
	}
	env := compatOpEnv{
		store: store,
		role:  role,
		op:    527,
		cube:  &catalog.CubeContractCatalog{Choices: []catalog.CubeContractChoice{{Material: 1}, {Material: 2}, {Material: 3}, {Material: 4}, {Material: 5}, {Material: 6}}},
		plain: []byte{7, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		send: func(kind byte, id uint16, payload []byte) error {
			replies = append(replies, struct {
				kind byte
				id   uint16
				body []byte
			}{kind, id, append([]byte(nil), payload...)})
			return nil
		},
		event: func(map[string]any) {},
	}
	handled, err := compatOpsDispatch(env)
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(replies) != 2 || replies[0].id != 527 || replies[0].body[0] != 1 || replies[0].body[1] != 7 || replies[0].body[2] != 3 {
		t.Fatalf("replies %+v", replies)
	}
	if replies[1].kind != 0 || replies[1].id != 889 || !bytesEqual(replies[1].body, []byte{0, 3, 0, 0, 0, 0, 0, 0}) {
		t.Fatalf("snapshot %+v", replies[1])
	}
	stored, ok, err := store.CompatRead(ctx, 4242, "cube.contract")
	if err != nil || !ok || len(stored) == 0 {
		t.Fatalf("stored %v %v %v", stored, ok, err)
	}
	var cube compatCubeState
	if json.Unmarshal(stored, &cube) != nil || cube.Selection != 3 {
		t.Fatalf("stored state %s", stored)
	}
}

func TestCompatWishRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, err := characters.Open(filepath.Join(t.TempDir(), "wish.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	role := &characters.Role{ID: 9}
	var snap []byte
	plain := make([]byte, 6)
	plain[0] = 0
	plain[1] = 1
	binary.LittleEndian.PutUint32(plain[2:], 555)
	env := compatOpEnv{store: store, role: role, op: 1346, plain: plain,
		send: func(kind byte, id uint16, payload []byte) error {
			if id == 1280 {
				snap = append([]byte(nil), payload...)
			}
			return nil
		},
		event: func(map[string]any) {}}
	if handled, err := compatOpsDispatch(env); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(snap) != 9 || snap[0] != 2 || snap[1] != 0 || snap[2] != 1 || binary.LittleEndian.Uint32(snap[3:]) != 555 || snap[7] != 1 || snap[8] != 0 {
		t.Fatalf("snapshot %x", snap)
	}
	got, ok, err := store.CompatRead(ctx, 9, "wish.items")
	if err != nil || !ok || len(got) == 0 {
		t.Fatalf("stored %v %v %v", got, ok, err)
	}
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCompatConquest115Handlers(t *testing.T) {
	ctx := context.Background()
	store, err := characters.Open(filepath.Join(t.TempDir(), "conquest.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	role := &characters.Role{ID: 77}
	var sent []struct {
		kind byte
		id   uint16
		body []byte
	}
	env := compatOpEnv{store: store, role: role, op: 2353, plain: []byte{1, 0, 0, 0}, event: func(map[string]any) {},
		send: func(kind byte, id uint16, payload []byte) error {
			sent = append(sent, struct {
				kind byte
				id   uint16
				body []byte
			}{kind, id, append([]byte(nil), payload...)})
			return nil
		}}
	if handled, err := compatOpsDispatch(env); !handled || err != nil {
		t.Fatalf("2353 handled=%v err=%v", handled, err)
	}
	if len(sent) != 4 || sent[0].id != 2353 || sent[0].body[0] != 1 || sent[1].id != 2762 || len(sent[1].body) != 4 || sent[2].id != 2763 || len(sent[2].body) != 24 || sent[3].id != 2768 || len(sent[3].body) != 38 {
		t.Fatalf("2353 sent %+v", sent)
	}
	// invalid mode -> 3-byte failure
	sent = nil
	env.plain = []byte{2, 0, 0, 0}
	if _, err := compatOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0].id != 2353 || len(sent[0].body) != 3 || sent[0].body[0] != 0 || sent[0].body[1] != 1 {
		t.Fatalf("bad mode %+v", sent)
	}
	// 2282 town snapshot -> N2626 279 bytes
	sent = nil
	env.op, env.plain = 2282, nil
	if _, err := compatOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0].kind != 0 || sent[0].id != 2626 || len(sent[0].body) != 279 {
		t.Fatalf("2282 %+v", sent)
	}
	// 2283 score persists
	sent = nil
	env.op, env.plain = 2283, make([]byte, 8)
	binary.LittleEndian.PutUint64(env.plain, 1234)
	if _, err := compatOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	raw, ok, err := store.CompatRead(ctx, 77, "dreamtower.state")
	if err != nil || !ok || !bytesContains(raw, "1234") {
		t.Fatalf("dreamtower state %s %v %v", raw, ok, err)
	}
	// 2285 content 30 -> 19-byte failure, content 36 falls through
	sent = nil
	env.op, env.plain = 2285, make([]byte, 8)
	binary.LittleEndian.PutUint64(env.plain, 30)
	if handled, err := compatOpsDispatch(env); !handled || err != nil || len(sent) != 1 || sent[0].id != 2285 || len(sent[0].body) != 19 {
		t.Fatalf("2285/30 handled=%v err=%v sent=%+v", handled, err, sent)
	}
	env.plain = make([]byte, 8)
	binary.LittleEndian.PutUint64(env.plain, 36)
	if handled, _ := compatOpsDispatch(env); handled {
		t.Fatal("2285/36 must fall through to channel conquest flow")
	}
}

func bytesContains(b []byte, s string) bool {
	for i := 0; i+len(s) <= len(b); i++ {
		if string(b[i:i+len(s)]) == s {
			return true
		}
	}
	return false
}
