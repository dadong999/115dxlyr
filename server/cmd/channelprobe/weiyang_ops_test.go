package main

import (
	"context"
	"dnflocal/internal/pvf"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

const (
	wyOddRareItem    uint32 = 400410171
	wyOddRareSealed  uint32 = 400410172
	wyCompassFloor1  uint32 = 490015175
	wyCompassFloor2  uint32 = 490015190
	wySoulMaterial   uint32 = 490015887
	wyFusionMaterial uint32 = 490015888
)

func testWeiyangCatalog() *catalog.WeiyangCatalog {
	return &catalog.WeiyangCatalog{
		GradeDivisions: 10,
		Real: map[byte]catalog.WeiyangOddRule{
			1: {ID: 1, Name: "all add absolute damage amplify", Color: catalog.WeiyangMountReal, Minimum: -50, Maximum: 50, MinimumPower: 0, MaximumPower: 0, EffectScale: 1},
			2: {ID: 2, Name: "dark add absolute damage amplify", Color: catalog.WeiyangMountReal, Minimum: -50, Maximum: 50, MinimumPower: 0, MaximumPower: 0, EffectScale: 1},
		},
		Virtual: map[byte]catalog.WeiyangOddRule{
			1: {ID: 1, Name: "all add absolute damage amplify", Color: catalog.WeiyangMountRed, Minimum: 0, Maximum: 50, MinimumPower: 10, MaximumPower: 50, EffectScale: 1},
		},
		Floors: map[int]catalog.WeiyangFloor{
			1: {Number: 1, OptionCount: 2, Routes: []catalog.WeiyangRoute{{Item: wyCompassFloor1, Dungeon: 400000187}}},
			2: {Number: 2, OptionCount: 3, Routes: []catalog.WeiyangRoute{{Item: wyCompassFloor2, Dungeon: 400000188}}},
		},
		Routes: map[uint32]catalog.WeiyangRoute{
			wyCompassFloor1: {Item: wyCompassFloor1, Dungeon: 400000187},
			wyCompassFloor2: {Item: wyCompassFloor2, Dungeon: 400000188},
		},
		Compound: map[catalog.WeiyangCompoundKey][]catalog.WeiyangCost{
			{Real: true, Rarity: "rare", CostMode: catalog.WeiyangCostOnlyMaterial}:     {{Item: wySoulMaterial, Count: 2}},
			{Real: true, Rarity: "rare", CostMode: catalog.WeiyangCostMaterialsAndGold}: {{Item: wySoulMaterial, Count: 1}, {Item: 0, Count: 5000}},
			{Real: false, Rarity: "rare", CostMode: catalog.WeiyangCostOnlyMaterial}:    {{Item: wySoulMaterial, Count: 1}},
		},
		Rates: map[catalog.WeiyangRateKey][]int{
			{Real: true, Kind: "trade", A: "unseal", B: "unseal"}:  {0, 1, 0},
			{Real: true, Kind: "trade", A: "seal", B: "seal"}:      {0, 1, 0},
			{Real: true, Kind: "rarity", A: "rare", B: "rare"}:     {0, 1, 0, 0},
			{Real: false, Kind: "trade", A: "trade", B: "trade"}:   {0, 1, 0},
			{Real: true, Kind: "trade", A: "seal", B: "unseal"}:    {0, 1, 0},
			{Real: true, Kind: "rarity", A: "unique", B: "rare"}:   {0, 1, 0, 0},
			{Real: false, Kind: "trade", A: "unseal", B: "unseal"}: {0, 1, 0},
		},
		OutcomesReal: []catalog.WeiyangOutcome{
			{Item: wyOddRareItem, Trade: "seal", Options: 1, Mounts: []catalog.WeiyangColor{catalog.WeiyangMountReal}},
			{Item: wyOddRareSealed, Trade: "seal", Options: 2, Mounts: []catalog.WeiyangColor{catalog.WeiyangMountReal}},
		},
		OutcomesVirtual: []catalog.WeiyangOutcome{
			{Item: 400410000, Trade: "seal", Options: 1, Mounts: []catalog.WeiyangColor{catalog.WeiyangMountRed}},
			{Item: 400410001, Trade: "trade", Options: 1, Mounts: []catalog.WeiyangColor{catalog.WeiyangMountRed}},
		},
		SingleAdditionalOptions: []byte{5},
		FusionMaterials:         []uint32{wyFusionMaterial},
		SealingGrades: map[bool]map[int]catalog.WeiyangCost{
			true:  {1: {Item: wySoulMaterial, Count: 50}, 2: {Item: wySoulMaterial, Count: 50}, 6: {Item: wySoulMaterial, Count: 50}},
			false: {1: {Item: 490015886, Count: 50}},
		},
		SealingExceptions: map[bool]map[byte]catalog.WeiyangCost{},
	}
}

func newWeiyangEnv(t *testing.T, roleID int64) (compatOpEnv, *[]dnlSentPacket) {
	t.Helper()
	prevCatalog, prevHook := weiyangCatalog, weiyangMetaHook
	weiyangCatalog = testWeiyangCatalog()
	weiyangMetaHook = func(template uint32) (weiyangItemMeta, bool) {
		switch template {
		case wyOddRareItem, wyOddRareSealed:
			return weiyangItemMeta{Kind: "[odd]", Rarity: "rare", Attach: "[sealing]", Mounts: []catalog.WeiyangColor{catalog.WeiyangMountReal}}, true
		case 400410000:
			return weiyangItemMeta{Kind: "[odd]", Rarity: "rare", Attach: "[sealing]", Mounts: []catalog.WeiyangColor{catalog.WeiyangMountRed}}, true
		case wyCompassFloor1, wyCompassFloor2:
			return weiyangItemMeta{Kind: "[compass]", Rarity: "rare"}, true
		}
		return weiyangItemMeta{}, false
	}
	t.Cleanup(func() {
		weiyangCatalog, weiyangMetaHook = prevCatalog, prevHook
	})

	store, err := characters.Open(filepath.Join(t.TempDir(), "weiyang.sqlite"))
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
		session: "test",
		store:   store,
		role:    &characters.Role{ID: roleID},
		raw:     make([]byte, 29),
		send: func(kind byte, id uint16, payload []byte) error {
			*sent = append(*sent, dnlSentPacket{kind: kind, id: id, body: append([]byte(nil), payload...)})
			return nil
		},
		event: func(m map[string]any) { t.Logf("event: %v", m) },
	}
	return env, sent
}

// weiyangOddState builds a 212-byte odd/compass state with options laid out at
// offset 128/132 (odd) or 128 (compass option ids).
func weiyangOddState(template uint32, sealed bool, options []catalog.WeiyangOption) []byte {
	state := make([]byte, 212)
	binary.LittleEndian.PutUint32(state[2:6], template)
	if sealed {
		state[13] = 1
	}
	for i, o := range options {
		if i >= 4 {
			break
		}
		state[128+i] = o.ID
		if o.Value < 0 {
			state[132+i] = byte(int8(o.Value))
		} else {
			state[132+i] = byte(o.Value)
		}
	}
	return state
}

func findWeiyangReply(sent []dnlSentPacket, op uint16) (dnlSentPacket, bool) {
	for i := len(sent) - 1; i >= 0; i-- {
		if sent[i].kind == 1 && sent[i].id == op {
			return sent[i], true
		}
	}
	return dnlSentPacket{}, false
}

func seedWeiyangMaterial(t *testing.T, env compatOpEnv, role int64, template, count uint32) {
	t.Helper()
	if _, err := env.store.GrantBagItem(context.Background(), role, "wy-mat-"+string(rune('a'+template%26)), template, count, 0, "[material]"); err != nil {
		t.Fatalf("seed material %d: %v", template, err)
	}
}

func TestWeiyangCompoundMergesOddsAndConsumesMaterial(t *testing.T) {
	env, sent := newWeiyangEnv(t, 9101)
	ctx := context.Background()
	role := int64(9101)
	if _, _, err := env.store.CollectGoldOnce(ctx, role, "wy-gold", 10000); err != nil {
		t.Fatal(err)
	}
	// 两件稀有辟邪玉的 [only material] 报价各 2 个辟邪玉魂,合并为 4 个。
	seedWeiyangMaterial(t, env, role, wySoulMaterial, 4)

	first := weiyangOddState(wyOddRareItem, false, []catalog.WeiyangOption{{ID: 1, Value: 10}})
	second := weiyangOddState(wyOddRareItem, false, []catalog.WeiyangOption{{ID: 2, Value: 20}})
	if _, err := env.store.WeiyangGrantItem(ctx, role, characters.WeiyangOddSpace, 1, wyOddRareItem, 0, first); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.WeiyangGrantItem(ctx, role, characters.WeiyangOddSpace, 2, wyOddRareItem, 0, second); err != nil {
		t.Fatal(err)
	}
	// material is in the [material] page (121..176); find its slot.
	items, _ := env.store.Items(ctx, role)
	materialSlot := int32(-1)
	for _, it := range items {
		if it.Space == 0 && it.Template == wySoulMaterial {
			materialSlot = int32(it.Slot)
			break
		}
	}
	if materialSlot < 0 {
		t.Fatal("material not seeded")
	}

	req := gamewire.WeiyangCompoundRequest{
		CostMode:     catalog.WeiyangCostOnlyMaterial,
		FirstSlot:    1,
		FirstItem:    wyOddRareItem,
		SecondSlot:   2,
		SecondItem:   wyOddRareItem,
		MaterialSlot: materialSlot,
	}
	env.op = gamewire.WeiyangCompoundOp
	env.seq = 7
	env.plain = gamewire.BuildWeiyangCompound(req)
	handled, err := cn115OpsDispatch(env)
	if !handled || err != nil {
		t.Fatalf("dispatch handled=%v err=%v", handled, err)
	}
	reply, ok := findWeiyangReply(*sent, gamewire.WeiyangCompoundOp)
	if !ok {
		t.Fatalf("missing 1784 reply: %+v", *sent)
	}
	if len(reply.body) != 16 || reply.body[0] != 1 {
		t.Fatalf("reply must be a 16-byte success: %x", reply.body)
	}
	if slot := int32(binary.LittleEndian.Uint32(reply.body[5:9])); slot != 1 {
		t.Fatalf("destination slot=%d want 1", slot)
	}
	// 第二个格位被删除,第一个格位换成合成产物(2 条词条 + 已封印标记)。
	dest, ok, err := env.store.WeiyangItemAt(ctx, role, characters.WeiyangOddSpace, 1)
	if err != nil || !ok {
		t.Fatalf("dest item missing: %v %v", ok, err)
	}
	if dest.Template != wyOddRareSealed {
		t.Fatalf("dest template=%d want %d", dest.Template, wyOddRareSealed)
	}
	if dest.State[13] != 1 {
		t.Fatalf("seal trade must set state[13]=1: %x", dest.State[13])
	}
	if dest.State[128] != 1 || dest.State[132] != 10 || dest.State[129] != 2 || dest.State[133] != 20 {
		t.Fatalf("merged options mismatch: %x", dest.State[128:136])
	}
	if _, ok, _ := env.store.WeiyangItemAt(ctx, role, characters.WeiyangOddSpace, 2); ok {
		t.Fatal("second odd must be consumed")
	}
	items, _ = env.store.Items(ctx, role)
	for _, it := range items {
		if it.Space == 0 && it.Template == wySoulMaterial {
			t.Fatalf("material stack must be consumed: %+v", it)
		}
	}
	// 重放同一序列同请求必须幂等(不再消耗/改写)。
	before := append([]byte(nil), dest.State...)
	if _, err := env.store.WeiyangCommitCraft(ctx, role, characters.WeiyangCommit{
		Session: env.session, Op: env.op, Sequence: env.seq, Identity: weiyangIdentityCompound(req),
		Response: gamewire.WeiyangCraftResult(0, 1),
		Writes:   []characters.WeiyangWrite{{Space: characters.WeiyangOddSpace, Slot: 1, State: nil}},
	}); err != nil {
		t.Fatalf("replay must succeed: %v", err)
	}
	after, _, _ := env.store.WeiyangItemAt(ctx, role, characters.WeiyangOddSpace, 1)
	if string(after.State) != string(before) {
		t.Fatal("replay must not mutate inventory")
	}
}

func TestWeiyangSealingMarksSealedAndConsumesSoul(t *testing.T) {
	env, sent := newWeiyangEnv(t, 9102)
	ctx := context.Background()
	role := int64(9102)
	seedWeiyangMaterial(t, env, role, wySoulMaterial, 50)

	state := weiyangOddState(wyOddRareItem, false, []catalog.WeiyangOption{{ID: 1, Value: 10}})
	if _, err := env.store.WeiyangGrantItem(ctx, role, characters.WeiyangOddSpace, 5, wyOddRareItem, 0, state); err != nil {
		t.Fatal(err)
	}
	items, _ := env.store.Items(ctx, role)
	materialSlot := int32(-1)
	for _, it := range items {
		if it.Space == 0 && it.Template == wySoulMaterial {
			materialSlot = int32(it.Slot)
		}
	}
	req := gamewire.WeiyangSealingRequest{Slot: 5, Item: wyOddRareItem, MaterialSlot: materialSlot}
	env.op = gamewire.WeiyangSealingOp
	env.seq = 3
	env.plain = gamewire.BuildWeiyangSealing(req)
	handled, err := cn115OpsDispatch(env)
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	reply, ok := findWeiyangReply(*sent, gamewire.WeiyangSealingOp)
	if !ok || len(reply.body) != 16 || reply.body[0] != 1 {
		t.Fatalf("missing 1785 success reply: %+v", reply)
	}
	sealed, ok, _ := env.store.WeiyangItemAt(ctx, role, characters.WeiyangOddSpace, 5)
	if !ok || sealed.State[13] != 1 {
		t.Fatalf("odd must become sealed: ok=%v state13=%d", ok, sealed.State[13])
	}
	if sealed.Template != wyOddRareItem {
		t.Fatalf("sealed template=%d want %d", sealed.Template, wyOddRareItem)
	}
	items, _ = env.store.Items(ctx, role)
	for _, it := range items {
		if it.Space == 0 && it.Template == wySoulMaterial {
			t.Fatalf("sealing must consume 50 soul: %+v", it)
		}
	}
}

func TestWeiyangCompassCompoundNeedsFourSameFloorAndChargesGold(t *testing.T) {
	env, sent := newWeiyangEnv(t, 9103)
	ctx := context.Background()
	role := int64(9103)
	if _, _, err := env.store.CollectGoldOnce(ctx, role, "wy-gold", 20000); err != nil {
		t.Fatal(err)
	}
	for slot := int16(0); slot < 4; slot++ {
		state := make([]byte, 212)
		binary.LittleEndian.PutUint32(state[2:6], wyCompassFloor1)
		state[128] = byte(slot + 1)
		if _, err := env.store.WeiyangGrantItem(ctx, role, characters.WeiyangCompassSpace, slot, wyCompassFloor1, 0, state); err != nil {
			t.Fatal(err)
		}
	}
	req := gamewire.WeiyangCompassCompoundRequest{}
	for i := int32(0); i < 4; i++ {
		req.Inputs[i] = gamewire.WeiyangCompassInput{Slot: i, Item: wyCompassFloor1}
	}
	env.op = gamewire.WeiyangCompassCompoundOp
	env.seq = 2
	env.plain = gamewire.BuildWeiyangCompassCompound(req)
	handled, err := cn115OpsDispatch(env)
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	reply, ok := findWeiyangReply(*sent, gamewire.WeiyangCompassCompoundOp)
	if !ok || len(reply.body) != 16 || reply.body[0] != 1 {
		t.Fatalf("missing 1823 success reply: %+v", reply)
	}
	dest, ok, _ := env.store.WeiyangItemAt(ctx, role, characters.WeiyangCompassSpace, 0)
	if !ok || dest.Template != wyCompassFloor2 {
		t.Fatalf("dest compass=%+v ok=%v want %d", dest, ok, wyCompassFloor2)
	}
	for slot := int16(1); slot < 4; slot++ {
		if _, ok, _ := env.store.WeiyangItemAt(ctx, role, characters.WeiyangCompassSpace, slot); ok {
			t.Fatalf("compass slot %d must be consumed", slot)
		}
	}
	gold, _ := env.store.Gold(ctx, role)
	if gold != 0 {
		t.Fatalf("gold=%d want 0 after 20000 charge", gold)
	}
	// 司南不足时拒绝并回失败包。
	env.seq = 3
	sent2 := *sent
	handled, err = cn115OpsDispatch(env)
	if !handled || err != nil {
		t.Fatalf("second dispatch handled=%v err=%v", handled, err)
	}
	reply, ok = findWeiyangReply(*sent, gamewire.WeiyangCompassCompoundOp)
	if !ok || reply.body[0] != 0 {
		t.Fatalf("missing inputs must fail: %+v (prev=%d)", reply, len(sent2))
	}
}

func TestWeiyangCompassFusionJadeRaisesMagic(t *testing.T) {
	env, sent := newWeiyangEnv(t, 9104)
	ctx := context.Background()
	role := int64(9104)
	compassState := make([]byte, 212)
	binary.LittleEndian.PutUint32(compassState[2:6], wyCompassFloor1)
	if _, err := env.store.WeiyangGrantItem(ctx, role, characters.WeiyangCompassSpace, 0, wyCompassFloor1, 0, compassState); err != nil {
		t.Fatal(err)
	}
	jadeState := weiyangOddState(400410000, false, []catalog.WeiyangOption{{ID: 1, Value: 20}})
	if _, err := env.store.WeiyangGrantItem(ctx, role, characters.WeiyangOddSpace, 100, 400410000, 0, jadeState); err != nil {
		t.Fatal(err)
	}
	power := weiyangCatalog.OddPower(jadeState)
	if power <= 0 {
		t.Fatalf("jade power must be positive: %d", power)
	}
	req := gamewire.WeiyangCompassFusionRequest{Slot: 0, Item: wyCompassFloor1, MaterialSlot: 100, Tail: 47}
	env.op = gamewire.WeiyangCompassFusionOp
	env.seq = 9
	env.plain = gamewire.BuildWeiyangCompassFusion(req)
	handled, err := cn115OpsDispatch(env)
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	reply, ok := findWeiyangReply(*sent, gamewire.WeiyangCompassFusionOp)
	if !ok || len(reply.body) != 16 || reply.body[0] != 1 {
		t.Fatalf("missing 1824 success reply: %+v", reply)
	}
	after, ok, _ := env.store.WeiyangItemAt(ctx, role, characters.WeiyangCompassSpace, 0)
	if !ok {
		t.Fatal("compass missing after fusion")
	}
	if got := int(binary.LittleEndian.Uint16(after.State[138:140])); got != power {
		t.Fatalf("compass magic=%d want %d", got, power)
	}
	if after.State[137] != 1 {
		t.Fatalf("compass population=%d want 1", after.State[137])
	}
	if _, ok, _ := env.store.WeiyangItemAt(ctx, role, characters.WeiyangOddSpace, 100); ok {
		t.Fatal("jade must be consumed")
	}
}

func TestWeiyangRealCraftIndex(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		t.Skip("requires real script cache and items.db")
	}
	a, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c, archive, db, memo := weiyangCatalog, weiyangArchive, weiyangItemsDB, weiyangMetaMemo
	defer func() {
		if weiyangItemsDB != nil && weiyangItemsDB != db {
			weiyangItemsDB.Close()
		}
		weiyangCatalog, weiyangArchive, weiyangItemsDB, weiyangMetaMemo = c, archive, db, memo
	}()
	weiyangMetaMemo = map[uint32]weiyangItemMeta{}
	initWeiyangCatalog(a, path)
	meta, ok := weiyangItemMetaOf(wyOddRareItem)
	if !ok || weiyangCatalog == nil || meta.Kind != "[odd]" || meta.Rarity == "" || meta.Attach == "" || len(meta.Mounts) == 0 {
		t.Fatalf("odd meta=%+v ok=%v", meta, ok)
	}
	t.Logf("odd meta=%+v", meta)
}
func TestWeiyangStaleSource567(t *testing.T) {
	env, _ := newWeiyangEnv(t, 9107)
	ctx := t.Context()
	old, err := env.store.WeiyangGrantItem(ctx, 9107, 48, 0, wyCompassFloor1, 0, weiyangOddState(wyCompassFloor1, false, nil))
	if err != nil {
		t.Fatal(err)
	}
	state := append([]byte(nil), old.State...)
	state[128] = 5
	c := characters.WeiyangCommit{Op: 1824, Session: "one", Sequence: 42, Identity: []byte{1}, Response: gamewire.WeiyangCraftResult(0, 0), Writes: []characters.WeiyangWrite{{Before: old, Space: 48, Slot: 0, Template: old.Template, State: state}}}
	if _, err := env.store.WeiyangCommitCraft(ctx, 9107, c); err != nil {
		t.Fatal(err)
	}
	c.Session = "two"
	c.Writes[0].State = nil
	if res, err := env.store.WeiyangCommitCraft(ctx, 9107, c); err == nil {
		t.Fatal("accepted stale write or replay", res)
	}
	cur, ok, err := env.store.WeiyangItemAt(ctx, 9107, 48, 0)
	if err != nil || !ok || cur.State[128] != 5 {
		t.Fatal("updated item lost", err)
	}
	c.Writes[0].Before = cur
	c.Writes[0].State = state
	if res, err := env.store.WeiyangCommitCraft(ctx, 9107, c); err != nil || res.Replayed {
		t.Fatal("new login", err, res)
	}
}
