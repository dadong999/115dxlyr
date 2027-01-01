package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/characters"
)

func newParadoxEnv(t *testing.T, roleID int64) (compatOpEnv, *[]dnlSentPacket) {
	t.Helper()
	store, err := characters.Open(filepath.Join(t.TempDir(), "paradox.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.OpenGameplay(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := store.OpenQuestsAndWallets(context.Background()); err != nil {
		t.Fatal(err)
	}
	sent := &[]dnlSentPacket{}
	env := compatOpEnv{
		store: store,
		role:  &characters.Role{ID: roleID},
		raw:   make([]byte, 21),
		plain: make([]byte, 8),
		send: func(kind byte, id uint16, payload []byte) error {
			*sent = append(*sent, dnlSentPacket{kind: kind, id: id, body: append([]byte(nil), payload...)})
			return nil
		},
		event: func(map[string]any) {},
	}
	return env, sent
}

func paradoxPackets(sent []dnlSentPacket, kind byte, id uint16) []dnlSentPacket {
	var out []dnlSentPacket
	for _, p := range sent {
		if p.kind == kind && p.id == id {
			out = append(out, p)
		}
	}
	return out
}

func TestParadoxHuntQuotaAndFameGate(t *testing.T) {
	env, sent := newParadoxEnv(t, 9204)
	ctx := context.Background()
	env.op = 2399
	env.raw = make([]byte, 21)
	env.plain = make([]byte, 8)
	env.plain[1] = 0
	// 名望不足:失败包 + 提示。
	if _, err := paradoxOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack := paradoxPackets(*sent, 1, 2399)
	if len(ack) != 1 || ack[0].body[0] != 0 || ack[0].body[1] != 22 {
		t.Fatalf("hunt without fame must fail: %+v", ack)
	}
	notice := paradoxPackets(*sent, 0, 488)
	if len(notice) != 1 {
		t.Fatalf("hunt fail must send 488 notice")
	}
	// 每日次数用尽:即使名望不足也先报次数耗尽。
	st, _ := env.store.ParadoxState(ctx, 9204, time.Now())
	st.HuntCount = paradoxHuntDailyQuota
	if err := env.store.ParadoxSave(ctx, 9204, st); err != nil {
		t.Fatal(err)
	}
	*sent = nil
	if _, err := paradoxOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack = paradoxPackets(*sent, 1, 2399)
	if len(ack) != 1 || ack[0].body[0] != 0 {
		t.Fatalf("exhausted quota must fail: %+v", ack)
	}
}
