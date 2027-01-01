package main

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestDnlSellRollbackAndReplay(t *testing.T) {
	env, sent := newDnlEnv(t, 8302)
	ctx := t.Context()
	const template = 10332537
	item, err := env.store.GrantBagItem(ctx, env.role.ID, "sell", template, 2, 0, "[material expert job]")
	if err != nil {
		t.Fatal(err)
	}
	env.op, env.raw, env.plain, env.session = 1926, make([]byte, 25), make([]byte, 12), "home"
	binary.LittleEndian.PutUint32(env.plain[4:], uint32(item.Slot))
	binary.LittleEndian.PutUint32(env.plain[8:], 1)
	sell := func(wantAck byte, qty, balance uint32) {
		t.Helper()
		*sent = nil
		if _, err := cn115OpsDispatch(env); err != nil {
			t.Fatal(err)
		}
		ack, ok := findDnlPacket(*sent, 1, 1926)
		if !ok || len(ack.body) != 13 || ack.body[0] != wantAck {
			t.Fatalf("sale ack %v", ack)
		}
		if got := rewardCount(t, env, template); got != qty {
			t.Fatalf("quantity %d want %d", got, qty)
		}
		if got, e := env.store.DnlSealBalance(ctx, env.role.ID); e != nil || got != balance {
			t.Fatalf("balance %d want %d %v", got, balance, e)
		}
	}
	if err = env.store.DnlSetSealBalance(ctx, env.role.ID, math.MaxUint32); err != nil {
		t.Fatal(err)
	}
	sell(0, 2, math.MaxUint32)
	if err = env.store.DnlSetSealBalance(ctx, env.role.ID, 10); err != nil {
		t.Fatal(err)
	}
	sell(1, 1, 14)
	sell(1, 1, 14)
	env.seq++
	sell(1, 0, 18)
	sell(1, 0, 18)
}
