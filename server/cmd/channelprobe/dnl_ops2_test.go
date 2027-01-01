package main

import (
	"context"
	"encoding/binary"
	"testing"
	"time"

	"dnflocal/internal/gamewire"
)

func stubDnlItems(kind string) func(uint32) (string, bool, uint32, bool) {
	return func(uint32) (string, bool, uint32, bool) { return kind, true, 0, true }
}

func TestDnlNpcGiftConsumesMaterialAndRaisesFavor(t *testing.T) {
	env, sent := newDnlEnv(t, 8001)
	ctx := context.Background()
	if _, err := env.store.DnlMaterialBagAdd(ctx, 10332537, 2); err != nil {
		t.Fatal(err)
	}
	plain := make([]byte, 8)
	binary.LittleEndian.PutUint32(plain[0:4], 400001302)
	binary.LittleEndian.PutUint32(plain[4:8], 10332537)
	env.op = 1913
	env.raw = make([]byte, 21)
	env.plain = plain
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1913)
	if !ok || len(ack.body) != 12 || ack.body[0] != 1 {
		t.Fatalf("1913 ack=%+v", *sent)
	}
	if binary.LittleEndian.Uint32(ack.body[1:5]) != 400001302 || binary.LittleEndian.Uint32(ack.body[5:9]) != 10332537 {
		t.Fatalf("ack echo wrong: %x", ack.body)
	}
	if bar := binary.LittleEndian.Uint16(ack.body[10:12]); bar != 10 {
		t.Fatalf("favor bar=%d want 10", bar)
	}
	bag, _ := env.store.DnlMaterialBag(ctx)
	if bag[10332537] != 1 {
		t.Fatalf("material bag=%v want 1 left", bag)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlNpcListNotify); !ok {
		t.Fatalf("gift must push 2074: %+v", *sent)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlMaterialBag); !ok {
		t.Fatalf("gift must push 2086: %+v", *sent)
	}
	// 材料不足:不回包,只刷新 NPC 列表与材料袋。
	*sent = nil
	plain[1+3] = 0x99 // 换一个不存在的 item
	binary.LittleEndian.PutUint32(plain[4:8], 10339999)
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	if _, ok := findDnlPacket(*sent, 1, 1913); ok {
		t.Fatalf("missing material must not ack: %+v", *sent)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlNpcListNotify); !ok {
		t.Fatalf("missing material must still push 2074")
	}
}

func TestDnlGatherRewardsOncePerWave(t *testing.T) {
	env, sent := newDnlEnv(t, 8002)
	ctx := context.Background()
	env.op = 1915
	env.raw = make([]byte, 21)
	env.plain = []byte{0, 7}
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1915)
	if !ok || len(ack.body) != 4 || ack.body[0] != 1 || ack.body[1] != 0 || ack.body[2] != 7 || ack.body[3] != 1 {
		t.Fatalf("gather ack=%x", ack.body)
	}
	bag, _ := env.store.DnlMaterialBag(ctx)
	if bag[10332527] != 1 {
		t.Fatalf("gather reward missing: %v", bag)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlMaterialBag); !ok {
		t.Fatalf("gather must push 2086")
	}
	// 同一波重复采集:仍回 ACK 但奖励数为 0,材料不再增加。
	*sent = nil
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, _ = findDnlPacket(*sent, 1, 1915)
	if ack.body[3] != 0 {
		t.Fatalf("repeat gather reward count=%d want 0", ack.body[3])
	}
	bag, _ = env.store.DnlMaterialBag(ctx)
	if bag[10332527] != 1 {
		t.Fatalf("repeat gather duplicated reward: %v", bag)
	}
}

func TestDnlCommissionStartAndClaimBoxes(t *testing.T) {
	env, sent := newDnlEnv(t, 8003)
	ctx := context.Background()
	env.itemInfo = stubDnlItems("[booster]")
	env.op = 1914
	env.raw = make([]byte, 21)

	start := make([]byte, 6)
	start[0] = 1
	binary.LittleEndian.PutUint32(start[1:5], 400001302)
	start[5] = 6
	env.plain = start
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1914)
	if !ok || len(ack.body) != 8 || ack.body[0] != 1 || ack.body[1] != 1 {
		t.Fatalf("commission start ack=%x", ack.body)
	}
	if binary.LittleEndian.Uint32(ack.body[2:6]) != 400001302 {
		t.Fatalf("ack npc wrong: %x", ack.body)
	}
	from, to, exists, err := env.store.DnlCommission(ctx, 8003, 400001302)
	if err != nil || !exists || to-from != 6*3600 {
		t.Fatalf("commission stored from=%d to=%d exists=%v err=%v", from, to, exists, err)
	}

	// 到期结算:礼盒进普通背包,委托被核销,回 mode=2 弹窗。
	now := uint32(time.Now().Unix())
	if err = env.store.DnlSetCommission(ctx, 8003, 400001302, now-2*3600, now-10); err != nil {
		t.Fatal(err)
	}
	*sent = nil
	claim := make([]byte, 6)
	claim[0] = 2
	binary.LittleEndian.PutUint32(claim[1:5], 400001302)
	env.plain = claim
	if _, err = cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	popup, ok := findDnlPacket(*sent, 1, 1914)
	if !ok || popup.body[0] != 1 || popup.body[1] != 2 || popup.body[7] != 1 {
		t.Fatalf("commission claim popup=%+v", *sent)
	}
	if got := binary.LittleEndian.Uint32(popup.body[8:12]); got != 10333705 {
		t.Fatalf("reward item=%d want 10333705", got)
	}
	if _, _, exists, _ = env.store.DnlCommission(ctx, 8003, 400001302); exists {
		t.Fatalf("commission was not consumed")
	}
	items, err := env.store.Items(ctx, 8003)
	if err != nil {
		t.Fatal(err)
	}
	foundBox := false
	for _, it := range items {
		if it.Template == 10333705 {
			foundBox = true
		}
	}
	if !foundBox {
		t.Fatalf("reward box not placed in bag: %+v", items)
	}
}

func TestDnlCommissionGoodmanAcceleratesFarm(t *testing.T) {
	env, sent := newDnlEnv(t, 8004)
	ctx := context.Background()
	now := uint32(time.Now().Unix())
	if _, _, err := env.store.DnlAddFarmPlot(ctx, 8004, 1, 10332626, 1000, now); err != nil {
		t.Fatal(err)
	}
	if err := env.store.DnlSetCommission(ctx, 8004, 400001308, now-3600, now-10); err != nil {
		t.Fatal(err)
	}
	env.op = 1914
	env.raw = make([]byte, 21)
	claim := make([]byte, 6)
	claim[0] = 2
	binary.LittleEndian.PutUint32(claim[1:5], 400001308)
	env.plain = claim
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	if _, ok := findDnlPacket(*sent, 1, 1914); !ok {
		t.Fatalf("goodman claim must ack: %+v", *sent)
	}
	plots, err := env.store.DnlFarmPlots(ctx, 8004)
	if err != nil || len(plots) != 1 {
		t.Fatalf("plots=%v err=%v", plots, err)
	}
	// 金库加速:剩余时间按 0.6 折算,成熟时间应明显早于原来的 now+1000。
	if plots[0].MatureUnix >= now+1000 {
		t.Fatalf("farm growth was not accelerated: mature=%d now=%d", plots[0].MatureUnix, now)
	}
	if _, ok := findDnlPacket(*sent, 0, gamewire.DnlFarmPlots); !ok {
		t.Fatalf("goodman claim must push 2082")
	}
}

func TestDnlFarmPlantAndHarvest(t *testing.T) {
	env, sent := newDnlEnv(t, 8005)
	ctx := context.Background()
	if _, err := env.store.DnlBag4Add(ctx, 8005, 10332626, 1); err != nil {
		t.Fatal(err)
	}
	// 让每日任务包含与草莓(10332583)对应的 key 20。
	period := dnlPeriod6h(time.Now())
	if err := env.store.DnlSaveMissions(ctx, 8005, period, [3]uint32{20, 21, 22}, [3]int{0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	env.op = 1925
	env.raw = make([]byte, 21)
	plant := make([]byte, 9)
	plant[0] = 1
	binary.LittleEndian.PutUint32(plant[1:5], 1)
	binary.LittleEndian.PutUint32(plant[5:9], 10332626)
	env.plain = plant
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, ok := findDnlPacket(*sent, 1, 1925)
	if !ok || len(ack.body) != 1 || ack.body[0] != 1 {
		t.Fatalf("plant ack=%+v", *sent)
	}
	if have, _ := env.store.DnlBag4Count(ctx, 8005, 10332626); have != 0 {
		t.Fatalf("seed not consumed: %d", have)
	}
	if _, ok = findDnlPacket(*sent, 0, gamewire.DnlFarmPlots); !ok {
		t.Fatalf("plant must push 2082: %+v", *sent)
	}
	// 播种同样种子到其它地块应失败(无种子)。
	*sent = nil
	plant2 := append([]byte(nil), plant...)
	binary.LittleEndian.PutUint32(plant2[1:5], 2)
	env.plain = plant2
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, _ = findDnlPacket(*sent, 1, 1925)
	if ack.body[0] != 0 {
		t.Fatalf("plant without seed should fail, got %x", ack.body)
	}

	// 收获:作物入材料袋并推进每日任务。
	*sent = nil
	harvest := make([]byte, 9)
	harvest[0] = 3
	binary.LittleEndian.PutUint32(harvest[1:5], 1)
	env.plain = harvest
	if _, err := cn115OpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack, _ = findDnlPacket(*sent, 1, 1925)
	if ack.body[0] != 1 {
		t.Fatalf("harvest failed: %x", ack.body)
	}
	bag, _ := env.store.DnlMaterialBag(ctx)
	if bag[10332583] != 1 {
		t.Fatalf("crop missing from material bag: %v", bag)
	}
	mission, ok := findDnlPacket(*sent, 0, gamewire.DnlDailyMission)
	if !ok {
		t.Fatalf("harvest must push 2076: %+v", *sent)
	}
	if mission.body[2] != 1 {
		t.Fatalf("daily mission state=%d want 1", mission.body[2])
	}
}
