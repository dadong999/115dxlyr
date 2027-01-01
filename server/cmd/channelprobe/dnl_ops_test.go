package main

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

type dnlSentPacket struct {
	kind byte
	id   uint16
	body []byte
}

func newDnlEnv(t *testing.T, roleID int64) (compatOpEnv, *[]dnlSentPacket) {
	t.Helper()
	store, err := characters.Open(filepath.Join(t.TempDir(), "dnl.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.OpenGameplay(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 背包快照需要 wallets 表;真实服务端在角色创建时已存在,测试里借
	// ExpandGoldCarry 的建表步骤显式建一次(业务结果不关心)。
	_, _, _ = store.ExpandGoldCarry(context.Background(), roleID, "dnl-test", 1)
	sent := &[]dnlSentPacket{}
	env := compatOpEnv{
		store: store,
		role:  &characters.Role{ID: roleID},
		raw:   make([]byte, 29),
		send: func(kind byte, id uint16, payload []byte) error {
			*sent = append(*sent, dnlSentPacket{kind: kind, id: id, body: append([]byte(nil), payload...)})
			return nil
		},
		event: func(map[string]any) {},
	}
	return env, sent
}

func findDnlPacket(sent []dnlSentPacket, kind byte, id uint16) (dnlSentPacket, bool) {
	for _, p := range sent {
		if p.kind == kind && p.id == id {
			return p, true
		}
	}
	return dnlSentPacket{}, false
}

func TestDnlNpcGreetingRepliesAndPushesNpcList(t *testing.T) {
	env, sent := newDnlEnv(t, 7001)
	plain := make([]byte, 8)
	binary.LittleEndian.PutUint32(plain[0:4], 400001302)
	binary.LittleEndian.PutUint32(plain[4:8], 12)
	env.op = 1908
	env.raw = make([]byte, 21)
	env.plain = plain
	handled, err := cn115OpsDispatch(env)
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1908)
	if !ok || len(ack.body) != 1 || ack.body[0] != 1 {
		t.Fatalf("missing 1908 ack: %+v", *sent)
	}
	list, ok := findDnlPacket(*sent, 0, gamewire.DnlNpcListNotify)
	if !ok {
		t.Fatalf("missing 2074 npc list: %+v", *sent)
	}
	sync, ok := findDnlPacket(*sent, 0, gamewire.DnlNpcSyncNotify)
	if !ok || string(sync.body) != string(list.body) {
		t.Fatalf("2075 must mirror 2074 body")
	}
	// 首条应为法茵(商店标志 5),且列表覆盖 9 位常驻主 NPC。
	if got := binary.LittleEndian.Uint32(list.body[1:5]); got != gamewire.DnlNpcFaynID {
		t.Fatalf("first npc=%d want fayn", got)
	}
	if list.body[1+16] != 5 {
		t.Fatalf("fayn shop flag=%d want 5", list.body[1+16])
	}
	if count := int(list.body[0]); count < 9 {
		t.Fatalf("npc count=%d want >= 9", count)
	}
	// 对话进度写进了状态:400001302 -> 12(且不会被 main NPC 默认值覆盖)。
	rows, err := env.store.DnlDialogueRows(context.Background(), 7001)
	if err != nil || rows[400001302] != 12 {
		t.Fatalf("dialogue rows=%v err=%v", rows, err)
	}
}

func TestDnlTutorialSaveAtStepSixPushesVisitorAndNpcList(t *testing.T) {
	env, sent := newDnlEnv(t, 7002)
	plain := make([]byte, 8)
	binary.LittleEndian.PutUint32(plain[0:4], 6)
	binary.LittleEndian.PutUint32(plain[4:8], 3)
	env.op = 1928
	env.raw = make([]byte, 21)
	env.plain = plain
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	state, err := env.store.DnlState(context.Background(), 7002)
	if err != nil || state.TutorialStep != 6 || state.TutorialSub != 3 {
		t.Fatalf("state=%+v err=%v", state, err)
	}
	visitor, ok := findDnlPacket(*sent, 0, gamewire.DnlDailyVisitor)
	if !ok || len(visitor.body) != 8 {
		t.Fatalf("missing 2084 visitor: %+v", *sent)
	}
	npcID := binary.LittleEndian.Uint32(visitor.body[0:4])
	if npcID < 400001000 {
		t.Fatalf("visitor npc=%d not from pool", npcID)
	}
	if _, ok = findDnlPacket(*sent, 0, gamewire.DnlNpcListNotify); !ok {
		t.Fatalf("step>=6 must push 2074: %+v", *sent)
	}
	// 只升不降:更小的 step 不会覆盖。
	lower := make([]byte, 8)
	binary.LittleEndian.PutUint32(lower[0:4], 2)
	binary.LittleEndian.PutUint32(lower[4:8], 1)
	env.plain = lower
	if _, err = cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	if state, _ = env.store.DnlState(context.Background(), 7002); state.TutorialStep != 6 || state.TutorialSub != 3 {
		t.Fatalf("tutorial step regressed: %+v", state)
	}
}

func TestDnlClosetWearRequiresUnlockedOutfit(t *testing.T) {
	env, sent := newDnlEnv(t, 7003)
	ctx := context.Background()
	if ok, err := env.store.DnlClosetUnlock(ctx, 7003, 400001302, 2); err != nil || !ok {
		t.Fatalf("unlock=%v err=%v", ok, err)
	}
	plain := make([]byte, 5)
	binary.LittleEndian.PutUint32(plain[0:4], 400001302)
	plain[4] = 4 // 未解锁
	env.op = 1917
	env.raw = make([]byte, 18)
	env.plain = plain
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 0 {
		t.Fatalf("locked outfit must not push anything: %+v", *sent)
	}
	plain[4] = 2
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlNpcListNotify); !ok {
		t.Fatalf("closet change must push 2074: %+v", *sent)
	}
	wearing, unlocked, err := env.store.DnlClosetState(ctx, 7003, 400001302)
	if err != nil || wearing != 2 || len(unlocked) != 1 || unlocked[0] != 2 {
		t.Fatalf("closet state wearing=%d unlocked=%v err=%v", wearing, unlocked, err)
	}
}

func TestDnlStorageUpgradeAtMaxLevelRepliesZero(t *testing.T) {
	env, sent := newDnlEnv(t, 7004)
	env.op = 1912
	env.plain = nil
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	reply, ok := findDnlPacket(*sent, 1, 1912)
	if !ok || len(reply.body) != 1 || reply.body[0] != 0 {
		t.Fatalf("1912 reply=%+v want [0]", *sent)
	}
}

func TestDnlBagOrderReordersMaterialBag(t *testing.T) {
	env, sent := newDnlEnv(t, 7005)
	ctx := context.Background()
	for _, item := range []uint32{10332537, 10332548, 10332559} {
		if _, err := env.store.DnlMaterialBagAdd(ctx, item, 1); err != nil {
			t.Fatal(err)
		}
	}
	// 默认顺序按 itemId 升序。
	list, err := env.store.DnlMaterialBagOrdered(ctx, 7005)
	if err != nil || len(list) != 3 {
		t.Fatalf("list=%v err=%v", list, err)
	}
	plain := make([]byte, 6)
	plain[0] = 0
	binary.LittleEndian.PutUint32(plain[1:5], list[0].ItemID)
	plain[5] = 2
	env.op = 1911
	env.raw = make([]byte, 25)
	env.plain = plain
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlMaterialBag); !ok {
		t.Fatalf("reorder must push 2086: %+v", *sent)
	}
	order, err := env.store.DnlMaterialBagOrder(ctx, 7005)
	if err != nil || len(order) != 3 || order[0] != list[1].ItemID || order[2] != list[0].ItemID {
		t.Fatalf("saved order=%v err=%v", order, err)
	}
}

func TestDnlDailyMissionClaimAddsSeal(t *testing.T) {
	env, sent := newDnlEnv(t, 7006)
	ctx := context.Background()
	period := dnlPeriod6h(time.Now())
	keys, states, err := env.store.DnlMissions(ctx, 7006, period, func() ([3]uint32, [3]int, error) {
		return dnlRollDailyMissions(period)
	})
	if err != nil {
		t.Fatal(err)
	}
	states[0] = 1 // 该任务已达成待领取
	if err = env.store.DnlSaveMissions(ctx, 7006, period, keys, states); err != nil {
		t.Fatal(err)
	}
	before, err := env.store.DnlSealBalance(ctx, 7006)
	if err != nil {
		t.Fatal(err)
	}
	env.op = 1916
	env.raw = make([]byte, 21)
	env.plain = []byte{byte(keys[0])}
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1916)
	if !ok || len(ack.body) != 1 || ack.body[0] != 1 {
		t.Fatalf("1916 ack=%+v want [1]", *sent)
	}
	seal, ok := findDnlPacket(*sent, 0, gamewire.DnlSealBalance)
	if !ok || binary.LittleEndian.Uint32(seal.body) != before+dnlDailyMissionSealReward {
		t.Fatalf("2078 seal=%x want +%d from %d", seal.body, dnlDailyMissionSealReward, before)
	}
	if _, ok = findDnlPacket(*sent, 0, gamewire.DnlDailyMission); !ok {
		t.Fatalf("claim must push 2076: %+v", *sent)
	}
	// 重复领取不再发奖。
	*sent = nil
	if _, err = cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, _ = findDnlPacket(*sent, 1, 1916)
	if ack.body[0] != 0 {
		t.Fatalf("second claim should fail, got %x", ack.body)
	}
	if after, _ := env.store.DnlSealBalance(ctx, 7006); after != before+dnlDailyMissionSealReward {
		t.Fatalf("seal changed on replay: %d", after)
	}
}
