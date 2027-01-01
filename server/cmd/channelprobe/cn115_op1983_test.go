package main

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"testing"

	"dnflocal/internal/characters"
)

type cn115ProtoSent struct {
	kind byte
	op   uint16
	body []byte
}

func newAchievementEnv(t *testing.T) (compatOpEnv, *[]cn115ProtoSent) {
	t.Helper()
	store, err := characters.Open(filepath.Join(t.TempDir(), "achievement-cp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ctx := context.Background()
	if err = store.OpenGameplay(ctx); err != nil {
		t.Fatal(err)
	}
	role, err := store.Create(ctx, "成就测试甲", 3, make([]byte, 16))
	if err != nil {
		t.Fatal(err)
	}
	var sent []cn115ProtoSent
	env := compatOpEnv{
		store: store,
		role:  &role,
		send: func(kind byte, id uint16, payload []byte) error {
			sent = append(sent, cn115ProtoSent{kind: kind, op: id, body: append([]byte(nil), payload...)})
			return nil
		},
		event: func(map[string]any) {},
	}
	return env, &sent
}

func TestCn115Op1983AchievementSnapshot(t *testing.T) {
	env, sent := newAchievementEnv(t)
	// 角色 1 级,职业 100 分类里没有达标成就;这里验证 kind=1 分类领取仍会回一份
	// 完整 N2168 快照(总积分 0),不会走 C# 的 notice==null 静默分支。
	plain := make([]byte, 16)
	binary.LittleEndian.PutUint32(plain[0:4], 1)
	binary.LittleEndian.PutUint32(plain[4:8], 100)
	env.op = 1983
	env.raw = make([]byte, 29)
	env.plain = plain
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(*sent) != 1 || (*sent)[0].op != 2168 || (*sent)[0].kind != 0 {
		t.Fatalf("unexpected packets %+v", *sent)
	}
	body := (*sent)[0].body
	// 4B 分类数 + 6*12 + 4B 条目数 + 767*20 + 10B 尾部。
	want := 4 + 6*12 + 4 + 767*20 + 10
	if len(body) != want {
		t.Fatalf("notice len=%d want %d", len(body), want)
	}
	if n := binary.LittleEndian.Uint32(body[0:4]); n != 6 {
		t.Fatalf("category count=%d", n)
	}
	total := binary.LittleEndian.Uint32(body[4+6*12+4+767*20:])
	if total != 0 {
		t.Fatalf("total=%d want 0", total)
	}
}

func TestCn115Op1984AchievementReputationEcho(t *testing.T) {
	env, sent := newAchievementEnv(t)
	plain := make([]byte, 4)
	binary.LittleEndian.PutUint32(plain, uint32(int32(10)))
	env.op = 1984
	env.raw = make([]byte, 17)
	env.plain = plain
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(*sent) < 2 || (*sent)[0].op != 2168 {
		t.Fatalf("missing 2168 first: %+v", *sent)
	}
	if (*sent)[1].kind != 1 || (*sent)[1].op != 1984 || string((*sent)[1].body) != string(plain) {
		t.Fatalf("1984 echo=%+v", (*sent)[1])
	}
	// 末尾应有 N2 外观刷新。
	found2 := false
	for _, p := range *sent {
		if p.kind == 0 && p.op == 2 {
			found2 = true
		}
	}
	if !found2 {
		t.Fatalf("missing appearance refresh N2: %+v", *sent)
	}
	// 铭牌 9 非法 → 静默,不发任何包。
	env2, sent2 := newAchievementEnv(t)
	bad := make([]byte, 4)
	binary.LittleEndian.PutUint32(bad, 9)
	env2.op, env2.raw, env2.plain = 1984, make([]byte, 17), bad
	if _, err := cn115OpsDispatch(env2); err != nil {
		t.Fatal(err)
	}
	if len(*sent2) != 0 {
		t.Fatalf("invalid reputation must be silent: %+v", *sent2)
	}
}
