package main

import (
	"context"
	"encoding/binary"
	"testing"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func weiyangActionEnv(t *testing.T, env compatOpEnv, mode byte, slot int32) compatOpEnv {
	t.Helper()
	body := make([]byte, 6)
	body[0] = 1
	body[1] = mode
	binary.LittleEndian.PutUint32(body[2:6], uint32(slot))
	env.op = gamewire.WeiyangCompassActionOp
	env.raw = make([]byte, 21)
	env.plain = body
	return env
}

func TestWeiyangCompassActionSelectClearEnter(t *testing.T) {
	env, sent := newWeiyangEnv(t, 9201)
	ctx := context.Background()
	role := int64(9201)
	state := make([]byte, 212)
	binary.LittleEndian.PutUint32(state[2:6], wyCompassFloor1)
	if _, err := env.store.WeiyangGrantItem(ctx, role, characters.WeiyangCompassSpace, 0, wyCompassFloor1, 0, state); err != nil {
		t.Fatal(err)
	}

	// mode 0: 选择持有的司南 → 1783 result + 2043 selection state + 持久化选择。
	env = weiyangActionEnv(t, env, 0, 0)
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("select handled=%v err=%v", handled, err)
	}
	reply, ok := findWeiyangReply(*sent, gamewire.WeiyangCompassActionOp)
	if !ok || len(reply.body) != 10 || reply.body[0] != 1 || reply.body[5] != 0 || binary.LittleEndian.Uint32(reply.body[6:10]) != 0 {
		t.Fatalf("bad 1783 select reply: %+v", reply)
	}
	if st, ok := findDnlPacket(*sent, 0, 2043); !ok || len(st.body) != 12 {
		t.Fatalf("missing 2043 selection state: %+v", st)
	}
	sel, ok, err := env.store.CompatRead(ctx, role, "weiyang.selected_compass")
	if err != nil || !ok || len(sel) != 4 || binary.LittleEndian.Uint32(sel) != 0 {
		t.Fatalf("selection not persisted: ok=%v sel=%x err=%v", ok, sel, err)
	}

	// mode 0 选一个不存在的司南 → 拒绝 Failure(1)。
	*sent = nil
	env = weiyangActionEnv(t, env, 0, 5)
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("missing-compass handled=%v err=%v", handled, err)
	}
	if reply, ok := findWeiyangReply(*sent, gamewire.WeiyangCompassActionOp); !ok || len(reply.body) != 3 || reply.body[0] != 0 || binary.LittleEndian.Uint16(reply.body[1:3]) != 1 {
		t.Fatalf("bad missing-compass reply: %+v", reply)
	}

	// mode 1: 取消选择 → result 带 mode=1,并清空选择。
	*sent = nil
	env = weiyangActionEnv(t, env, 1, 0)
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("clear handled=%v err=%v", handled, err)
	}
	if reply, ok := findWeiyangReply(*sent, gamewire.WeiyangCompassActionOp); !ok || len(reply.body) != 10 || reply.body[5] != 1 {
		t.Fatalf("bad clear reply: %+v", reply)
	}
	if sel, ok, _ := env.store.CompatRead(ctx, role, "weiyang.selected_compass"); ok && len(sel) > 0 {
		t.Fatalf("selection not cleared: %x", sel)
	}

	// mode 2: Go 无未央幻境副本运行器 → C# 拒绝体 Failure(1)。
	*sent = nil
	env = weiyangActionEnv(t, env, 2, 0)
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("enter handled=%v err=%v", handled, err)
	}
	if reply, ok := findWeiyangReply(*sent, gamewire.WeiyangCompassActionOp); !ok || len(reply.body) != 3 || reply.body[0] != 0 || binary.LittleEndian.Uint16(reply.body[1:3]) != 1 {
		t.Fatalf("bad enter reply: %+v", reply)
	}
}
