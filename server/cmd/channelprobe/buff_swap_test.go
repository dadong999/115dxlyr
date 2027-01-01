package main

import (
	"context"
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"

	_ "modernc.org/sqlite"
)

// 用部署目录的真实脚本缓存与装备查询验证增益强化保存:
// 选技能 / 绑定/解除装备 / 装备栏位不匹配拒绝 / 未学习技能拒绝 / 重放幂等。
func TestBuffSwapEditFromStagedCatalogs(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		path = filepath.Join("..", "..", "catalogs", "cn-permanent", "scripts-conquest.db")
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("requires CN script cache")
	}
	archive, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	equipment, err := catalog.NewPVFEquipmentLookup(archive)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := loadBuffSwapRuntime(archive, equipment)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "buff.db")
	store, err := characters.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if store != nil {
			_ = store.Close()
		}
	}()
	if err = store.OpenGameplay(ctx); err != nil {
		t.Fatal(err)
	}
	options := make([]byte, 12)
	options[4], options[6] = 255, 3 // 女法师第 3 转职,对应增益技能 306
	if _, err = store.Create(ctx, "BuffSwapTester", 3, options); err != nil {
		t.Fatal(err)
	}
	roles, err := store.List(ctx)
	if err != nil || len(roles) != 1 {
		t.Fatalf("roles = %v %v", roles, err)
	}
	role := roles[0]
	role.Level = 115
	if role.Profession != 3 || role.Growth != 3 {
		t.Fatalf("role job = %d growth = %d, want 3/3", role.Profession, role.Growth)
	}
	// 建表并写入已学习技能 306(与实测存档里该职业技能一致)。
	if _, _, err = store.ReadBuffSwap(ctx, role.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = raw.Exec(`INSERT INTO learned_skills(character_id,tree,skill,level,spent,source) VALUES(?,0,306,1,0,'test')`, role.ID); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	store, err = characters.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.OpenGameplay(ctx); err != nil {
		t.Fatal(err)
	}
	coat, err := store.Collect(ctx, role.ID, "buff-swap:test-coat", 100051414, 60)
	if err != nil {
		t.Fatal(err)
	}
	if coat.Space != 0 || coat.ID == 0 {
		t.Fatalf("collected coat = %+v", coat)
	}
	skillReq := func(skill uint16) []byte {
		out := make([]byte, 8)
		binary.LittleEndian.PutUint16(out[0:2], skill)
		out[2], out[3] = gamewire.BuffSwapSkillTarget, gamewire.BuffSwapEmptySpace
		binary.LittleEndian.PutUint16(out[4:6], 0xffff)
		return out
	}
	itemReq := func(skill uint16, target, space byte, slot uint16) []byte {
		out := make([]byte, 8)
		binary.LittleEndian.PutUint16(out[0:2], skill)
		out[2], out[3] = target, space
		binary.LittleEndian.PutUint16(out[4:6], slot)
		return out
	}
	clearReq := func(skill uint16, target byte) []byte {
		out := make([]byte, 8)
		binary.LittleEndian.PutUint16(out[0:2], skill)
		out[2], out[3] = target, gamewire.BuffSwapEmptySpace
		binary.LittleEndian.PutUint16(out[4:6], 0xffff)
		return out
	}
	// 选技能
	resp, ok, reason := runtime.edit(ctx, store, role, skillReq(306), 1, true)
	if !ok || len(resp) != 8 || resp[0] != 1 {
		t.Fatalf("select skill = ok %v resp %x reason %s", ok, resp, reason)
	}
	snap, err := runtime.snapshot(ctx, store, role)
	if err != nil || binary.LittleEndian.Uint16(snap[0:2]) != 306 || snap[2] != 0 {
		t.Fatalf("skill snapshot = %x %v", snap, err)
	}
	// 同一序列号+同一请求重放返回成功且不重复写入
	resp, ok, reason = runtime.edit(ctx, store, role, skillReq(306), 1, true)
	if !ok || resp[0] != 1 {
		t.Fatalf("replay = ok %v resp %x reason %s", ok, resp, reason)
	}
	// 未学习技能 81(召唤师)在该职业分支下应被拒绝
	resp, ok, _ = runtime.edit(ctx, store, role, skillReq(81), 2, true)
	if ok || resp[0] != 0 || binary.LittleEndian.Uint16(resp[1:3]) != 19 {
		t.Fatalf("unlearned skill = ok %v resp %x", ok, resp)
	}
	// 绑定上衣到 14 栏位
	resp, ok, reason = runtime.edit(ctx, store, role, itemReq(306, 14, coat.Space, coat.Slot), 3, true)
	if !ok || resp[0] != 1 {
		t.Fatalf("bind coat = ok %v resp %x reason %s", ok, resp, reason)
	}
	snap, err = runtime.snapshot(ctx, store, role)
	if err != nil || binary.LittleEndian.Uint16(snap[0:2]) != 306 || snap[2] != 1 || snap[4] != 14 || snap[5] != coat.Space || binary.LittleEndian.Uint16(snap[6:8]) != coat.Slot {
		t.Fatalf("coat snapshot = %x %v", snap, err)
	}
	// 把上衣塞到 15(护肩栏位)应被物品类型校验拒绝
	resp, ok, _ = runtime.edit(ctx, store, role, itemReq(306, 15, coat.Space, coat.Slot), 4, true)
	if ok || resp[0] != 0 {
		t.Fatalf("wrong target accepted: %x", resp)
	}
	// 不在城镇时拒绝
	resp, ok, _ = runtime.edit(ctx, store, role, skillReq(306), 5, false)
	if ok || resp[0] != 0 || binary.LittleEndian.Uint16(resp[1:3]) != 19 {
		t.Fatalf("non-town edit accepted: %x", resp)
	}
	// 解除 14 栏位绑定
	resp, ok, reason = runtime.edit(ctx, store, role, clearReq(306, 14), 6, true)
	if !ok || resp[0] != 1 {
		t.Fatalf("clear coat = ok %v resp %x reason %s", ok, resp, reason)
	}
	snap, err = runtime.snapshot(ctx, store, role)
	if err != nil || binary.LittleEndian.Uint16(snap[0:2]) != 306 || snap[2] != 0 {
		t.Fatalf("cleared snapshot = %x %v", snap, err)
	}
	// 装备身上(space 3, slot 14)时也可绑定,但只能绑到自己的栏位
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = raw.Exec(`UPDATE items SET space=3,slot=14 WHERE id=?`, coat.ID); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	store, err = characters.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.OpenGameplay(ctx); err != nil {
		t.Fatal(err)
	}
	resp, ok, reason = runtime.edit(ctx, store, role, itemReq(306, 14, 3, 14), 7, true)
	if !ok || resp[0] != 1 {
		t.Fatalf("bind worn coat = ok %v resp %x reason %s", ok, resp, reason)
	}
	resp, ok, _ = runtime.edit(ctx, store, role, itemReq(306, 12, 3, 14), 8, true)
	if ok || resp[0] != 0 {
		t.Fatalf("worn coat bound to other slot accepted: %x", resp)
	}
}
