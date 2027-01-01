package characters

import (
	"context"
	"database/sql"
	"fmt"
	"math"
)

// 家园(Dungeon and Life, DNL)状态持久化。对照 C# 参考实现(家园完整修复交付包
// v1.5.0)DungeonLifeStateCn115:原版把各子系统散落在 Server 目录下的若干 txt
// 文件里(dnl_seal.txt / dnl_dialogue.txt / dnl_farm.txt ...),这里统一落到
// characters 同一个 SQLite 库,按角色(或账号共享)建表。
//
// C# 材料袋是"账号共享"的(LoadBagFile 把所有角色行汇总到 SharedBagOwner=0),
// 因此 dnl_material_bag 不带 character_id;种子/渔具袋(dnl_bag4)按角色。

const (
	// DnlDefaultSeal 对应 C# ReadSealBalance 的默认值。
	DnlDefaultSeal uint32 = 171235
	// DnlMaterialBagCap 是材料袋最大格数(storage.cos 末档 240)。
	DnlMaterialBagCap = 240
)

// DnlBagItem 是材料袋里的一项(按槽位顺序)。
type DnlBagItem struct {
	ItemID uint32
	Count  uint32
}

// DnlState 是家园的标量状态:教程进度、生活印章、行动点数、富饶之泉等级。
type DnlState struct {
	TutorialStep uint32
	TutorialSub  uint32
	Seal         uint32
	SealSet      bool
	TownLevel    uint32
	PlayPoint    uint32
	PlayPointSet bool
}

const dnlSchema = `
CREATE TABLE IF NOT EXISTS dnl_state(
	character_id INTEGER PRIMARY KEY,
	tutorial_step INTEGER NOT NULL DEFAULT 0,
	tutorial_sub INTEGER NOT NULL DEFAULT 0,
	seal INTEGER NOT NULL DEFAULT 171235,
	seal_set INTEGER NOT NULL DEFAULT 0,
	town_level INTEGER NOT NULL DEFAULT 1,
	play_point INTEGER NOT NULL DEFAULT 88,
	play_point_set INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS dnl_dialogue(
	character_id INTEGER NOT NULL, npc_id INTEGER NOT NULL, progress INTEGER NOT NULL,
	PRIMARY KEY(character_id,npc_id));
CREATE TABLE IF NOT EXISTS dnl_favor(
	character_id INTEGER NOT NULL, npc_id INTEGER NOT NULL, favor INTEGER NOT NULL DEFAULT 0,
	gift_day TEXT NOT NULL DEFAULT '', gift_count INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(character_id,npc_id));
CREATE TABLE IF NOT EXISTS dnl_closet(
	character_id INTEGER NOT NULL, npc_id INTEGER NOT NULL, outfit INTEGER NOT NULL,
	wearing INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(character_id,npc_id,outfit));
CREATE TABLE IF NOT EXISTS dnl_material_bag(
	item_id INTEGER PRIMARY KEY, count INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS dnl_material_order(
	character_id INTEGER NOT NULL, item_id INTEGER NOT NULL, position INTEGER NOT NULL,
	PRIMARY KEY(character_id,item_id));
CREATE TABLE IF NOT EXISTS dnl_bag4(
	character_id INTEGER NOT NULL, item_id INTEGER NOT NULL, count INTEGER NOT NULL,
	PRIMARY KEY(character_id,item_id));
CREATE TABLE IF NOT EXISTS dnl_farm(
	character_id INTEGER NOT NULL, plot_id INTEGER NOT NULL, seed_item_id INTEGER NOT NULL,
	mature_unix INTEGER NOT NULL, boosted INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(character_id,plot_id));
CREATE TABLE IF NOT EXISTS dnl_commission(
	character_id INTEGER NOT NULL, npc_id INTEGER NOT NULL, start_unix INTEGER NOT NULL,
	end_unix INTEGER NOT NULL, PRIMARY KEY(character_id,npc_id));
CREATE TABLE IF NOT EXISTS dnl_secret_shop(
	character_id INTEGER PRIMARY KEY, shop_id INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS dnl_missions(
	character_id INTEGER PRIMARY KEY, period TEXT NOT NULL,
	k0 INTEGER NOT NULL, s0 INTEGER NOT NULL, k1 INTEGER NOT NULL, s1 INTEGER NOT NULL,
	k2 INTEGER NOT NULL, s2 INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS dnl_visitor(
	character_id INTEGER PRIMARY KEY, period TEXT NOT NULL, npc_id INTEGER NOT NULL, quest_id INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS dnl_visitor_done(
	character_id INTEGER NOT NULL, period TEXT NOT NULL, quest_id INTEGER NOT NULL,
	PRIMARY KEY(character_id,period,quest_id));
CREATE TABLE IF NOT EXISTS dnl_recipes(
	character_id INTEGER NOT NULL, recipe_no INTEGER NOT NULL, PRIMARY KEY(character_id,recipe_no));
CREATE TABLE IF NOT EXISTS dnl_buildings(
	character_id INTEGER NOT NULL, kind INTEGER NOT NULL, x INTEGER NOT NULL, y INTEGER NOT NULL,
	level INTEGER NOT NULL DEFAULT 1, PRIMARY KEY(character_id,kind,x,y));
`

func (s *Store) openDnlSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, dnlSchema)
	return err
}

func (s *Store) dnlEnsure(ctx context.Context, role int64) error {
	if err := s.openDnlSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO dnl_state(character_id) VALUES(?)`, role)
	return err
}

// ---------------------------------------------------------------------------
// 标量状态:教程进度 / 印章 / 行动点数 / 富饶之泉等级
// ---------------------------------------------------------------------------

// DnlState reads the character's home scalar state.
func (s *Store) DnlState(ctx context.Context, role int64) (DnlState, error) {
	var out DnlState
	if err := s.dnlEnsure(ctx, role); err != nil {
		return out, err
	}
	var sealSet, pointSet int
	err := s.db.QueryRowContext(ctx, `SELECT tutorial_step,tutorial_sub,seal,seal_set,town_level,play_point,play_point_set
		FROM dnl_state WHERE character_id=?`, role).
		Scan(&out.TutorialStep, &out.TutorialSub, &out.Seal, &sealSet, &out.TownLevel, &out.PlayPoint, &pointSet)
	out.SealSet = sealSet != 0
	out.PlayPointSet = pointSet != 0
	return out, err
}

// DnlSaveTutorialStep mirrors SaveDnlTutorialStep:只升不降(step 优先,同步时比 sub)。
// 返回是否真的写入。
func (s *Store) DnlSaveTutorialStep(ctx context.Context, role int64, step, sub uint32) (bool, error) {
	if role <= 0 {
		return false, nil
	}
	if err := s.dnlEnsure(ctx, role); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE dnl_state SET tutorial_step=?, tutorial_sub=?
		WHERE character_id=? AND (tutorial_step < ? OR (tutorial_step = ? AND tutorial_sub < ?))`,
		step, sub, role, step, step, sub)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// DnlSealBalance mirrors ReadSealBalance:未设置过的角色回默认 171235。
func (s *Store) DnlSealBalance(ctx context.Context, role int64) (uint32, error) {
	state, err := s.DnlState(ctx, role)
	if err != nil {
		return 0, err
	}
	if !state.SealSet {
		return DnlDefaultSeal, nil
	}
	return state.Seal, nil
}

// DnlSetSealBalance mirrors WriteSealBalance.
func (s *Store) DnlSetSealBalance(ctx context.Context, role int64, seal uint32) error {
	if role <= 0 {
		return nil
	}
	if err := s.dnlEnsure(ctx, role); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE dnl_state SET seal=?, seal_set=1 WHERE character_id=?`, seal, role)
	return err
}

// DnlTownLevel mirrors ReadDnlTownLevel(默认 1 级)。
func (s *Store) DnlTownLevel(ctx context.Context, role int64) (uint32, error) {
	state, err := s.DnlState(ctx, role)
	if err != nil {
		return 0, err
	}
	if state.TownLevel == 0 {
		return 1, nil
	}
	return state.TownLevel, nil
}

// DnlSetTownLevel 写富饶之泉/地标等级(供后续扩建玩法写入)。
func (s *Store) DnlSetTownLevel(ctx context.Context, role int64, level uint32) error {
	if err := s.dnlEnsure(ctx, role); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE dnl_state SET town_level=? WHERE character_id=?`, level, role)
	return err
}

// DnlArchiveBuildLevel mirrors GetArchiveBuildLevel:档案馆(type=4)等级,缺省满级 4。
func (s *Store) DnlArchiveBuildLevel(ctx context.Context, role int64) (uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	var level uint32
	err := s.db.QueryRowContext(ctx, `SELECT level FROM dnl_buildings WHERE character_id=? AND kind=4 LIMIT 1`, role).Scan(&level)
	if err == sql.ErrNoRows {
		return 4, nil
	}
	if err != nil {
		return 0, err
	}
	if level < 1 {
		level = 1
	}
	if level > 4 {
		level = 4
	}
	return level, nil
}

// ---------------------------------------------------------------------------
// NPC 对话进度 / 好感 / 送礼次数
// ---------------------------------------------------------------------------

// DnlDialogueRows mirrors GetDnlDialogueRows:返回 npcId -> 对话进度。
func (s *Store) DnlDialogueRows(ctx context.Context, role int64) (map[uint32]byte, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT npc_id,progress FROM dnl_dialogue WHERE character_id=?`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uint32]byte{}
	for rows.Next() {
		var npc uint32
		var progress int
		if err = rows.Scan(&npc, &progress); err != nil {
			return nil, err
		}
		out[npc] = byte(progress)
	}
	return out, rows.Err()
}

// DnlSaveDialogueProgress mirrors SaveDnlDialogueProgress:1..255 有效,只升不降。
func (s *Store) DnlSaveDialogueProgress(ctx context.Context, role int64, npcID, progress uint32) (bool, error) {
	if role <= 0 || npcID == 0 || progress == 0 || progress > 255 {
		return false, nil
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO dnl_dialogue(character_id,npc_id,progress) VALUES(?,?,?)
		ON CONFLICT(character_id,npc_id) DO UPDATE SET progress=excluded.progress WHERE excluded.progress > dnl_dialogue.progress`,
		role, npcID, int(progress))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// DnlNpcFavor mirrors GetNpcFavor.
func (s *Store) DnlNpcFavor(ctx context.Context, role int64, npcID uint32) (uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	var favor uint32
	err := s.db.QueryRowContext(ctx, `SELECT favor FROM dnl_favor WHERE character_id=? AND npc_id=?`, role, npcID).Scan(&favor)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return favor, err
}

// DnlAddNpcFavor mirrors AddNpcFavor:好感上限锁死 200。
func (s *Store) DnlAddNpcFavor(ctx context.Context, role int64, npcID, delta uint32) (uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	cur, err := s.DnlNpcFavor(ctx, role, npcID)
	if err != nil {
		return 0, err
	}
	next := uint64(cur) + uint64(delta)
	if next > 200 {
		next = 200
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO dnl_favor(character_id,npc_id,favor) VALUES(?,?,?)
		ON CONFLICT(character_id,npc_id) DO UPDATE SET favor=excluded.favor`, role, npcID, int(next))
	return uint32(next), err
}

// DnlFavoredNPCs mirrors GetAllFavoredNpcIds.
func (s *Store) DnlFavoredNPCs(ctx context.Context, role int64) ([]uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT npc_id FROM dnl_favor WHERE character_id=? AND npc_id<>0 ORDER BY npc_id`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uint32
	for rows.Next() {
		var npc uint32
		if err = rows.Scan(&npc); err != nil {
			return nil, err
		}
		out = append(out, npc)
	}
	return out, rows.Err()
}

// DnlTodayGiftCount mirrors GetTodayGiftCount(按本地日界 yyyymmdd)。
func (s *Store) DnlTodayGiftCount(ctx context.Context, role int64, npcID uint32, day string) (int, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	var storedDay string
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT gift_day,gift_count FROM dnl_favor WHERE character_id=? AND npc_id=?`, role, npcID).Scan(&storedDay, &count)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if storedDay != day {
		return 0, nil
	}
	if count < 0 {
		return 0, nil
	}
	return count, nil
}

// DnlAddTodayGiftCount mirrors AddTodayGiftCount(跨日重置为 1)。
func (s *Store) DnlAddTodayGiftCount(ctx context.Context, role int64, npcID uint32, day string) (int, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	cur, err := s.DnlTodayGiftCount(ctx, role, npcID, day)
	if err != nil {
		return 0, err
	}
	next := cur + 1
	_, err = s.db.ExecContext(ctx, `INSERT INTO dnl_favor(character_id,npc_id,gift_day,gift_count) VALUES(?,?,?,?)
		ON CONFLICT(character_id,npc_id) DO UPDATE SET gift_day=excluded.gift_day, gift_count=excluded.gift_count`,
		role, npcID, day, next)
	return next, err
}

// ---------------------------------------------------------------------------
// 衣柜(Cn115DnlClothes)
// ---------------------------------------------------------------------------

// DnlClothesNPCs 是衣柜系统覆盖的 3 位 NPC:阿伊、布比、Celyn。
var DnlClothesNPCs = []uint32{400001302, 400001303, 400001304}

// DnlClothesNPCIndex 返回 npc 在 DnlClothesNPCs 中的下标,不是衣柜 NPC 时返回 -1。
func DnlClothesNPCIndex(npcID uint32) int {
	for i, id := range DnlClothesNPCs {
		if id == npcID {
			return i
		}
	}
	return -1
}

// DnlClosetState mirrors Cn115DnlClothes.GetClientState:返回当前穿着与已解锁服装列表(升序)。
func (s *Store) DnlClosetState(ctx context.Context, role int64, npcID uint32) (byte, []byte, error) {
	wearing, unlocked, err := s.DnlClosetStateRaw(ctx, role, npcID)
	if err != nil {
		return 0, nil, err
	}
	return wearing, unlocked, nil
}

// DnlClosetStateRaw 返回 (wearing, unlocked, err),unlocked 是 1..6 的升序切片。
func (s *Store) DnlClosetStateRaw(ctx context.Context, role int64, npcID uint32) (byte, []byte, error) {
	if DnlClothesNPCIndex(npcID) < 0 {
		return 0, nil, nil
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT outfit,wearing FROM dnl_closet WHERE character_id=? AND npc_id=? ORDER BY outfit`, role, npcID)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var unlocked []byte
	var wearing byte
	unlockedSet := map[byte]bool{}
	for rows.Next() {
		var outfit, worn int
		if err = rows.Scan(&outfit, &worn); err != nil {
			return 0, nil, err
		}
		if outfit < 1 || outfit > 6 {
			continue
		}
		unlocked = append(unlocked, byte(outfit))
		unlockedSet[byte(outfit)] = true
		if worn != 0 {
			wearing = byte(outfit)
		}
	}
	if err = rows.Err(); err != nil {
		return 0, nil, err
	}
	if wearing != 0 && !unlockedSet[wearing] {
		wearing = 0
	}
	return wearing, unlocked, nil
}

// DnlClosetUnlock mirrors Cn115DnlClothes.Add:解锁并把该 outfit 设为当前穿着。
func (s *Store) DnlClosetUnlock(ctx context.Context, role int64, npcID uint32, outfit byte) (bool, error) {
	if DnlClothesNPCIndex(npcID) < 0 || outfit < 1 || outfit > 6 {
		return false, nil
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE dnl_closet SET wearing=0 WHERE character_id=? AND npc_id=?`, role, npcID); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO dnl_closet(character_id,npc_id,outfit,wearing) VALUES(?,?,?,1)
		ON CONFLICT(character_id,npc_id,outfit) DO UPDATE SET wearing=1`, role, npcID, int(outfit)); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// DnlClosetSetWearing mirrors Cn115DnlClothes.TrySetWearing。
// outfit=0 表示换回默认服装;非 0 必须已解锁。npc 不是衣柜 NPC 或 outfit 越界都拒绝。
func (s *Store) DnlClosetSetWearing(ctx context.Context, role int64, npcID uint32, outfit byte) (bool, error) {
	if DnlClothesNPCIndex(npcID) < 0 || outfit > 6 {
		return false, nil
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return false, err
	}
	if outfit != 0 {
		var found int
		err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM dnl_closet WHERE character_id=? AND npc_id=? AND outfit=?`, role, npcID, int(outfit)).Scan(&found)
		if err != nil {
			return false, err
		}
		if found == 0 {
			return false, nil
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE dnl_closet SET wearing=0 WHERE character_id=? AND npc_id=?`, role, npcID); err != nil {
		return false, err
	}
	if outfit != 0 {
		if _, err = tx.ExecContext(ctx, `UPDATE dnl_closet SET wearing=1 WHERE character_id=? AND npc_id=? AND outfit=?`, role, npcID, int(outfit)); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

// ---------------------------------------------------------------------------
// 材料袋(账号共享)与拖拽顺序
// ---------------------------------------------------------------------------

// DnlMaterialBag returns the shared material bag contents keyed by item id.
func (s *Store) DnlMaterialBag(ctx context.Context) (map[uint32]uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT item_id,count FROM dnl_material_bag WHERE count>0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uint32]uint32{}
	for rows.Next() {
		var id, count uint32
		if err = rows.Scan(&id, &count); err != nil {
			return nil, err
		}
		out[id] = count
	}
	return out, rows.Err()
}

// DnlMaterialBagAdd mirrors AddSavedBagItem(账号共享,累加)。
func (s *Store) DnlMaterialBagAdd(ctx context.Context, itemID, add uint32) (uint32, error) {
	if itemID == 0 || add == 0 {
		return 0, nil
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	var total uint32
	err := s.db.QueryRowContext(ctx, `INSERT INTO dnl_material_bag(item_id,count) VALUES(?,?)
		ON CONFLICT(item_id) DO UPDATE SET count=count+excluded.count RETURNING count`, itemID, add).Scan(&total)
	return total, err
}

// DnlMaterialBagRemove mirrors RemoveSavedBagItem:返回实际扣掉的数量。
func (s *Store) DnlMaterialBagRemove(ctx context.Context, itemID, want uint32) (uint32, error) {
	if itemID == 0 || want == 0 {
		return 0, nil
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var have uint32
	err = tx.QueryRowContext(ctx, `SELECT count FROM dnl_material_bag WHERE item_id=?`, itemID).Scan(&have)
	if err == sql.ErrNoRows || have == 0 {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	take := have
	if want < take {
		take = want
	}
	if take == have {
		_, err = tx.ExecContext(ctx, `DELETE FROM dnl_material_bag WHERE item_id=?`, itemID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE dnl_material_bag SET count=? WHERE item_id=?`, have-take, itemID)
	}
	if err != nil {
		return 0, err
	}
	return take, tx.Commit()
}

// DnlMaterialBagOrdered mirrors GetMaterialBagSlots:先按角色自定义顺序,其余按 itemId 升序,
// 最多 240 项。position 由 dnl_material_order 保存。
func (s *Store) DnlMaterialBagOrdered(ctx context.Context, role int64) ([]DnlBagItem, error) {
	rows, err := s.DnlMaterialBag(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	order, err := s.DnlMaterialBagOrder(ctx, role)
	if err != nil {
		return nil, err
	}
	var out []DnlBagItem
	seen := map[uint32]bool{}
	for _, id := range order {
		if count, ok := rows[id]; ok && count > 0 && !seen[id] {
			out = append(out, DnlBagItem{ItemID: id, Count: count})
			seen[id] = true
		}
	}
	// 其余按 itemId 升序(C# OrderBy(kv => kv.Key))。
	for id := range rows {
		_ = id
	}
	rest := make([]uint32, 0, len(rows))
	for id := range rows {
		if !seen[id] && rows[id] > 0 {
			rest = append(rest, id)
		}
	}
	sortUint32(rest)
	for _, id := range rest {
		if len(out) >= DnlMaterialBagCap {
			break
		}
		out = append(out, DnlBagItem{ItemID: id, Count: rows[id]})
	}
	if len(out) > DnlMaterialBagCap {
		out = out[:DnlMaterialBagCap]
	}
	return out, nil
}

// DnlMaterialBagOrder returns the saved custom order for a character.
func (s *Store) DnlMaterialBagOrder(ctx context.Context, role int64) ([]uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT item_id FROM dnl_material_order WHERE character_id=? ORDER BY position`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uint32
	for rows.Next() {
		var id uint32
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// DnlMaterialBagSaveOrder mirrors SaveBagOrder.
func (s *Store) DnlMaterialBagSaveOrder(ctx context.Context, role int64, itemIDs []uint32) error {
	if role <= 0 {
		return nil
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM dnl_material_order WHERE character_id=?`, role); err != nil {
		return err
	}
	for i, id := range itemIDs {
		if _, err = tx.ExecContext(ctx, `INSERT INTO dnl_material_order(character_id,item_id,position) VALUES(?,?,?)`, role, id, i); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func sortUint32(v []uint32) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j] < v[j-1]; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}

// ---------------------------------------------------------------------------
// 代工委托 / 神秘商店 / 每日任务 / 每日访客
// ---------------------------------------------------------------------------

// DnlCommission mirrors TryGetCommission.
func (s *Store) DnlCommission(ctx context.Context, role int64, npcID uint32) (uint32, uint32, bool, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, 0, false, err
	}
	var start, end uint32
	err := s.db.QueryRowContext(ctx, `SELECT start_unix,end_unix FROM dnl_commission WHERE character_id=? AND npc_id=?`, role, npcID).Scan(&start, &end)
	if err == sql.ErrNoRows {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	return start, end, true, nil
}

// DnlSetCommission mirrors SetCommission.
func (s *Store) DnlSetCommission(ctx context.Context, role int64, npcID, start, end uint32) error {
	if err := s.openDnlSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO dnl_commission(character_id,npc_id,start_unix,end_unix) VALUES(?,?,?,?)
		ON CONFLICT(character_id,npc_id) DO UPDATE SET start_unix=excluded.start_unix, end_unix=excluded.end_unix`, role, npcID, start, end)
	return err
}

// DnlSecretShop mirrors GetCurrentSecretShopId:已有合法货架就沿用,否则从 pool 里随机上架。
func (s *Store) DnlSecretShop(ctx context.Context, role int64, pool []uint32, pick func(n int) int) (uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	var current uint32
	err := s.db.QueryRowContext(ctx, `SELECT shop_id FROM dnl_secret_shop WHERE character_id=?`, role).Scan(&current)
	if err == nil && dnlValidSecretShop(current) {
		return current, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return 0, err
	}
	if len(pool) == 0 {
		return 0, fmt.Errorf("empty dnl secret shop pool")
	}
	idx := 0
	if pick != nil {
		idx = pick(len(pool))
	}
	chosen := pool[idx]
	if _, err = s.db.ExecContext(ctx, `INSERT INTO dnl_secret_shop(character_id,shop_id) VALUES(?,?)
		ON CONFLICT(character_id) DO UPDATE SET shop_id=excluded.shop_id`, role, chosen); err != nil {
		return 0, err
	}
	return chosen, nil
}

func dnlValidSecretShop(shopID uint32) bool {
	return shopID >= 100000625 && shopID <= 100000664 && !(shopID > 100000628 && shopID < 100000635)
}

// DnlMissions 读取(或在不存在/跨周期时用 roll 生成)当日 3 个每日任务。
func (s *Store) DnlMissions(ctx context.Context, role int64, period string, roll func() ([3]uint32, [3]int, error)) ([3]uint32, [3]int, error) {
	var keys [3]uint32
	var states [3]int
	if err := s.openDnlSchema(ctx); err != nil {
		return keys, states, err
	}
	var storedPeriod string
	err := s.db.QueryRowContext(ctx, `SELECT period,k0,s0,k1,s1,k2,s2 FROM dnl_missions WHERE character_id=?`, role).
		Scan(&storedPeriod, &keys[0], &states[0], &keys[1], &states[1], &keys[2], &states[2])
	if err == nil && storedPeriod == period && dnlMissionKeysValid(keys) && dnlMissionStatesValid(states) {
		return keys, states, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return keys, states, err
	}
	if roll == nil {
		return keys, states, fmt.Errorf("dnl missions missing and no roller")
	}
	keys, states, err = roll()
	if err != nil {
		return keys, states, err
	}
	if err = s.DnlSaveMissions(ctx, role, period, keys, states); err != nil {
		return keys, states, err
	}
	return keys, states, nil
}

// DnlSaveMissions 写入当日任务进度。
func (s *Store) DnlSaveMissions(ctx context.Context, role int64, period string, keys [3]uint32, states [3]int) error {
	if err := s.openDnlSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO dnl_missions(character_id,period,k0,s0,k1,s1,k2,s2) VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(character_id) DO UPDATE SET period=excluded.period,k0=excluded.k0,s0=excluded.s0,k1=excluded.k1,s1=excluded.s1,k2=excluded.k2,s2=excluded.s2`,
		role, period, keys[0], states[0], keys[1], states[1], keys[2], states[2])
	return err
}

func dnlMissionKeysValid(keys [3]uint32) bool {
	for _, k := range keys {
		if k < 20 || k > 31 {
			return false
		}
	}
	return true
}

func dnlMissionStatesValid(states [3]int) bool {
	for _, s := range states {
		if s < 0 || s > 255 {
			return false
		}
	}
	return true
}

// DnlVisitor 读当日访客缓存(无记录返回 ok=false)。
func (s *Store) DnlVisitor(ctx context.Context, role int64) (period string, npcID, questID uint32, ok bool, err error) {
	if err = s.openDnlSchema(ctx); err != nil {
		return
	}
	e := s.db.QueryRowContext(ctx, `SELECT period,npc_id,quest_id FROM dnl_visitor WHERE character_id=?`, role).Scan(&period, &npcID, &questID)
	if e == sql.ErrNoRows {
		return "", 0, 0, false, nil
	}
	if e != nil {
		err = e
		return
	}
	return period, npcID, questID, true, nil
}

// DnlSaveVisitor 写当日访客缓存。
func (s *Store) DnlSaveVisitor(ctx context.Context, role int64, period string, npcID, questID uint32) error {
	if err := s.openDnlSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO dnl_visitor(character_id,period,npc_id,quest_id) VALUES(?,?,?,?)
		ON CONFLICT(character_id) DO UPDATE SET period=excluded.period,npc_id=excluded.npc_id,quest_id=excluded.quest_id`, role, period, npcID, questID)
	return err
}

// DnlVisitorDone 读当日已完成的访客 normal 委托集合。
func (s *Store) DnlVisitorDone(ctx context.Context, role int64, period string) (map[uint32]bool, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT quest_id FROM dnl_visitor_done WHERE character_id=? AND period=?`, role, period)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uint32]bool{}
	for rows.Next() {
		var id uint32
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// DnlMarkVisitorDone 标记一个访客 normal 委托已完成。
func (s *Store) DnlMarkVisitorDone(ctx context.Context, role int64, period string, questID uint32) error {
	if err := s.openDnlSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO dnl_visitor_done(character_id,period,quest_id) VALUES(?,?,?)`, role, period, questID)
	return err
}

// ---------------------------------------------------------------------------
// 采集波次与已采点位(dnl_gather_*)
// ---------------------------------------------------------------------------

const dnlGatherDefaultRespawn = 600

// dnlGatherSchema 在 dnlSchema 之外补采集波次表(全局单行)与已采点位表。
const dnlGatherSchema = `
CREATE TABLE IF NOT EXISTS dnl_gather_state(
	id INTEGER PRIMARY KEY CHECK(id=1), next_wave INTEGER NOT NULL DEFAULT 0,
	respawn_sec INTEGER NOT NULL DEFAULT 600);
CREATE TABLE IF NOT EXISTS dnl_gather_collected(
	character_id INTEGER NOT NULL, wave INTEGER NOT NULL, slot INTEGER NOT NULL,
	PRIMARY KEY(character_id,wave,slot));
`

func (s *Store) openDnlGatherSchema(ctx context.Context) error {
	if err := s.openDnlSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, dnlGatherSchema)
	return err
}

// DnlNextGatherWave mirrors GetNextGatherWaveUnix:未到期沿用存档时间戳,
// 到期后推进为 now+period 并落盘(客户端据此刷新采集波次)。
func (s *Store) DnlNextGatherWave(ctx context.Context, now int64, period int64) (uint32, error) {
	if err := s.openDnlGatherSchema(ctx); err != nil {
		return 0, err
	}
	if period <= 0 {
		period = dnlGatherDefaultRespawn
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO dnl_gather_state(id,next_wave,respawn_sec) VALUES(1,0,?)`, period); err != nil {
		return 0, err
	}
	var saved int64
	if err = tx.QueryRowContext(ctx, `SELECT next_wave FROM dnl_gather_state WHERE id=1`).Scan(&saved); err != nil {
		return 0, err
	}
	if saved <= now {
		saved = now + period
		if _, err = tx.ExecContext(ctx, `UPDATE dnl_gather_state SET next_wave=? WHERE id=1`, saved); err != nil {
			return 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return uint32(saved), nil
}

// DnlConsumeGatherSlot mirrors TryConsumeGatherSlot(模板点位部分):
// 本波内首次采集返回 true 并记录,重复采集返回 false。
func (s *Store) DnlConsumeGatherSlot(ctx context.Context, role int64, wave uint32, slot byte) (bool, error) {
	if role <= 0 {
		return false, nil
	}
	if err := s.openDnlGatherSchema(ctx); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO dnl_gather_collected(character_id,wave,slot) VALUES(?,?,?)`, role, int64(wave), int(slot))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ---------------------------------------------------------------------------
// 农田(1925)与种子/渔具袋(bag4,CN2086 bagType=4)
// ---------------------------------------------------------------------------

// DnlFarmPlots mirrors GetFarmPlots:按 plotId 升序。
func (s *Store) DnlFarmPlots(ctx context.Context, role int64) ([]DnlFarmPlotRow, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT plot_id,seed_item_id,mature_unix,boosted FROM dnl_farm WHERE character_id=? ORDER BY plot_id`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DnlFarmPlotRow
	for rows.Next() {
		var row DnlFarmPlotRow
		var boosted int
		if err = rows.Scan(&row.PlotID, &row.SeedItemID, &row.MatureUnix, &boosted); err != nil {
			return nil, err
		}
		row.Boosted = boosted != 0
		out = append(out, row)
	}
	return out, rows.Err()
}

// DnlFarmPlotRow 是一块农田的状态。
type DnlFarmPlotRow struct {
	PlotID     uint32
	SeedItemID uint32
	MatureUnix uint32
	Boosted    bool
}

// DnlAddFarmPlot mirrors AddFarmPlot:地块已被占用(seed>0)时拒绝;否则按 now+growSec 计算成熟时间。
func (s *Store) DnlAddFarmPlot(ctx context.Context, role int64, plotID, seedItemID, growSec, now uint32) (uint32, bool, error) {
	if role <= 0 || seedItemID == 0 || growSec == 0 {
		return 0, false, nil
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, false, err
	}
	var existing int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM dnl_farm WHERE character_id=? AND plot_id=? AND seed_item_id>0`, role, plotID).Scan(&existing)
	if err != nil {
		return 0, false, err
	}
	if existing > 0 {
		return 0, false, nil
	}
	mature := now + growSec
	if _, err = s.db.ExecContext(ctx, `INSERT INTO dnl_farm(character_id,plot_id,seed_item_id,mature_unix,boosted) VALUES(?,?,?,?,0)
		ON CONFLICT(character_id,plot_id) DO UPDATE SET seed_item_id=excluded.seed_item_id, mature_unix=excluded.mature_unix, boosted=0`,
		role, plotID, seedItemID, mature); err != nil {
		return 0, false, err
	}
	return mature, true, nil
}

// DnlRemoveFarmPlot mirrors RemoveFarmPlot:返回移除的种子(无作物时为 ok=false)。
func (s *Store) DnlRemoveFarmPlot(ctx context.Context, role int64, plotID uint32) (uint32, bool, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, false, err
	}
	var seed uint32
	err := s.db.QueryRowContext(ctx, `SELECT seed_item_id FROM dnl_farm WHERE character_id=? AND plot_id=?`, role, plotID).Scan(&seed)
	if err == sql.ErrNoRows || seed == 0 {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if _, err = s.db.ExecContext(ctx, `DELETE FROM dnl_farm WHERE character_id=? AND plot_id=?`, role, plotID); err != nil {
		return 0, false, err
	}
	return seed, true, nil
}

// DnlFarmPlotSeed 返回地块上的种子(无则 0)。
func (s *Store) DnlFarmPlotSeed(ctx context.Context, role int64, plotID uint32) (uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	var seed uint32
	err := s.db.QueryRowContext(ctx, `SELECT seed_item_id FROM dnl_farm WHERE character_id=? AND plot_id=?`, role, plotID).Scan(&seed)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return seed, err
}

// DnlAccelerateFarmGrowth mirrors AccelerateFarmGrowth:缩短未成熟作物剩余时间,
// newRemain = max(1, round(remain*keepRatio)),返回受影响地块数。
func (s *Store) DnlAccelerateFarmGrowth(ctx context.Context, role int64, keepRatio float64, now uint32) (int, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT plot_id,mature_unix FROM dnl_farm WHERE character_id=? AND seed_item_id>0 AND mature_unix>?`, role, now)
	if err != nil {
		return 0, err
	}
	type upd struct {
		plot   uint32
		mature uint32
	}
	var updates []upd
	for rows.Next() {
		var plot, mature uint32
		if err = rows.Scan(&plot, &mature); err != nil {
			rows.Close()
			return 0, err
		}
		remain := float64(mature - now)
		newRemain := math.Round(remain * keepRatio)
		if newRemain < 1 {
			newRemain = 1
		}
		updates = append(updates, upd{plot: plot, mature: now + uint32(newRemain)})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	for _, u := range updates {
		if _, err = tx.ExecContext(ctx, `UPDATE dnl_farm SET mature_unix=? WHERE character_id=? AND plot_id=?`, u.mature, role, u.plot); err != nil {
			return 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return len(updates), nil
}

// DnlClearFarmBoosted mirrors ClearFarmBoosted.
func (s *Store) DnlClearFarmBoosted(ctx context.Context, role int64) error {
	if err := s.openDnlSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE dnl_farm SET boosted=0 WHERE character_id=?`, role)
	return err
}

// DnlBag4Count mirrors GetSavedBag4Count.
func (s *Store) DnlBag4Count(ctx context.Context, role int64, itemID uint32) (uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	var count uint32
	err := s.db.QueryRowContext(ctx, `SELECT count FROM dnl_bag4 WHERE character_id=? AND item_id=?`, role, itemID).Scan(&count)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return count, err
}

// DnlBag4Add mirrors AddSavedBag4Item.
func (s *Store) DnlBag4Add(ctx context.Context, role int64, itemID, add uint32) (uint32, error) {
	if role <= 0 || itemID == 0 || add == 0 {
		return 0, nil
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	var total uint32
	err := s.db.QueryRowContext(ctx, `INSERT INTO dnl_bag4(character_id,item_id,count) VALUES(?,?,?)
		ON CONFLICT(character_id,item_id) DO UPDATE SET count=count+excluded.count RETURNING count`, role, itemID, add).Scan(&total)
	return total, err
}

// DnlBag4Remove mirrors RemoveSavedBag4Item:返回实际扣减数量。
func (s *Store) DnlBag4Remove(ctx context.Context, role int64, itemID, want uint32) (uint32, error) {
	if role <= 0 || itemID == 0 || want == 0 {
		return 0, nil
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var have uint32
	err = tx.QueryRowContext(ctx, `SELECT count FROM dnl_bag4 WHERE character_id=? AND item_id=?`, role, itemID).Scan(&have)
	if err == sql.ErrNoRows || have == 0 {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	take := have
	if want < take {
		take = want
	}
	if take == have {
		_, err = tx.ExecContext(ctx, `DELETE FROM dnl_bag4 WHERE character_id=? AND item_id=?`, role, itemID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE dnl_bag4 SET count=? WHERE character_id=? AND item_id=?`, have-take, role, itemID)
	}
	if err != nil {
		return 0, err
	}
	return take, tx.Commit()
}

// DnlBag4List mirrors LoadBag4File 的按角色筛选并按 itemId 升序。
func (s *Store) DnlBag4List(ctx context.Context, role int64) ([]DnlBagItem, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT item_id,count FROM dnl_bag4 WHERE character_id=? AND count>0 ORDER BY item_id`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DnlBagItem
	for rows.Next() {
		var it DnlBagItem
		if err = rows.Scan(&it.ItemID, &it.Count); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// DnlConsumeCommission mirrors TryConsumeCommission:仅当已到期时核销并返回起止时间。
func (s *Store) DnlConsumeCommission(ctx context.Context, role int64, npcID uint32, now uint32) (uint32, uint32, bool, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, 0, false, err
	}
	var start, end uint32
	err := s.db.QueryRowContext(ctx, `SELECT start_unix,end_unix FROM dnl_commission WHERE character_id=? AND npc_id=?`, role, npcID).Scan(&start, &end)
	if err == sql.ErrNoRows {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	if now < end {
		return 0, 0, false, nil
	}
	if _, err = s.db.ExecContext(ctx, `DELETE FROM dnl_commission WHERE character_id=? AND npc_id=?`, role, npcID); err != nil {
		return 0, 0, false, err
	}
	return start, end, true, nil
}

// DnlRefreshSecretShop mirrors RefreshSecretShopId:换一个与当前不同的货架。
func (s *Store) DnlRefreshSecretShop(ctx context.Context, role int64, pool []uint32, pick func(n int) int) (uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, err
	}
	var old uint32
	_ = s.db.QueryRowContext(ctx, `SELECT shop_id FROM dnl_secret_shop WHERE character_id=?`, role).Scan(&old)
	var candidates []uint32
	for _, id := range pool {
		if id != old {
			candidates = append(candidates, id)
		}
	}
	if len(candidates) == 0 {
		return old, nil
	}
	idx := 0
	if pick != nil {
		idx = pick(len(candidates))
	}
	next := candidates[idx]
	if _, err := s.db.ExecContext(ctx, `INSERT INTO dnl_secret_shop(character_id,shop_id) VALUES(?,?)
		ON CONFLICT(character_id) DO UPDATE SET shop_id=excluded.shop_id`, role, next); err != nil {
		return 0, err
	}
	return next, nil
}

// ---------------------------------------------------------------------------
// 家园建筑/装饰/泉水坐标/主题(1922 建造动作)
// ---------------------------------------------------------------------------

const dnlBuildSchema = `
CREATE TABLE IF NOT EXISTS dnl_decorations(
	character_id INTEGER NOT NULL, obj_index INTEGER NOT NULL, x INTEGER NOT NULL, y INTEGER NOT NULL,
	PRIMARY KEY(character_id,x,y));
CREATE TABLE IF NOT EXISTS dnl_landmark(
	character_id INTEGER PRIMARY KEY, x INTEGER NOT NULL, y INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS dnl_theme(
	character_id INTEGER PRIMARY KEY, background INTEGER NOT NULL, tile INTEGER NOT NULL, weather INTEGER NOT NULL);
`

func (s *Store) openDnlBuildSchema(ctx context.Context) error {
	if err := s.openDnlSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, dnlBuildSchema)
	return err
}

// DnlBuilding 是一栋已放置建筑。
type DnlBuilding struct {
	Type  uint32
	X     uint32
	Y     uint32
	Level uint32
}

// DnlDecoration 是一件已放置装饰物。
type DnlDecoration struct {
	Index uint32
	X     uint32
	Y     uint32
}

// DnlRecordBuilding mirrors RecordPlacedBuilding:三栋初始小屋(6..8)按 (cid,type) 唯一,
// 其它建筑按 (type,x,y) 去重;新记录等级至少 1。
func (s *Store) DnlRecordBuilding(ctx context.Context, role int64, typ, x, y, level uint32) error {
	if role <= 0 || typ == 5 {
		return nil
	}
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return err
	}
	if level == 0 {
		level = 1
	}
	if typ >= 6 && typ <= 8 {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM dnl_buildings WHERE character_id=? AND kind=?`, role, typ); err != nil {
			return err
		}
	} else {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM dnl_buildings WHERE character_id=? AND kind=? AND x=? AND y=?`, role, typ, x, y); err != nil {
			return err
		}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO dnl_buildings(character_id,kind,x,y,level) VALUES(?,?,?,?,?)`, role, typ, x, y, level)
	return err
}

// DnlEnsurePrebuildBuildings mirrors EnsurePrebuildBuildings:补齐三栋官方预置小屋
// (6,10,0)/(7,17,0)/(8,20,0)。
func (s *Store) DnlEnsurePrebuildBuildings(ctx context.Context, role int64) error {
	if role <= 0 {
		return nil
	}
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return err
	}
	for _, d := range [][3]uint32{{6, 10, 0}, {7, 17, 0}, {8, 20, 0}} {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM dnl_buildings WHERE character_id=? AND kind=?`, role, d[0]).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := s.db.ExecContext(ctx, `INSERT INTO dnl_buildings(character_id,kind,x,y,level) VALUES(?,?,?,?,1)`, role, d[0], d[1], d[2]); err != nil {
				return err
			}
		}
	}
	return nil
}

// DnlUserBuildings mirrors ReadUserBuildings:返回角色的建筑(不含泉水 kind=5)。
func (s *Store) DnlUserBuildings(ctx context.Context, role int64) ([]DnlBuilding, error) {
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT kind,x,y,level FROM dnl_buildings WHERE character_id=? AND kind<>5 ORDER BY kind,x,y`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DnlBuilding
	for rows.Next() {
		var b DnlBuilding
		if err = rows.Scan(&b.Type, &b.X, &b.Y, &b.Level); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// DnlMoveBuilding mirrors MoveUserBuilding:按 (原坐标) 定位记录并改到新坐标;
// 未命中时按 reqType 兜底;泉水(type=5)走地标坐标表。
func (s *Store) DnlMoveBuilding(ctx context.Context, role int64, fromX, fromY, toX, toY, reqType uint32) (uint32, uint32, bool, error) {
	if role <= 0 {
		return 0, 0, false, nil
	}
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return 0, 0, false, err
	}
	var typ, x, y, level uint32
	err := s.db.QueryRowContext(ctx, `SELECT kind,x,y,level FROM dnl_buildings WHERE character_id=? AND x=? AND y=? LIMIT 1`, role, fromX, fromY).Scan(&typ, &x, &y, &level)
	if err == sql.ErrNoRows && reqType != 0 {
		err = s.db.QueryRowContext(ctx, `SELECT kind,x,y,level FROM dnl_buildings WHERE character_id=? AND kind=? LIMIT 1`, role, reqType).Scan(&typ, &x, &y, &level)
	}
	if err == sql.ErrNoRows {
		if reqType == 5 {
			if serr := s.DnlSetLandmarkPos(ctx, role, toX, toY); serr != nil {
				return 0, 0, false, serr
			}
			lv, lerr := s.DnlTownLevel(ctx, role)
			if lerr != nil {
				return 0, 0, false, lerr
			}
			return 5, lv, true, nil
		}
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE dnl_buildings SET x=?, y=? WHERE character_id=? AND kind=? AND x=? AND y=?`, toX, toY, role, typ, x, y); err != nil {
		return 0, 0, false, err
	}
	return typ, level, true, nil
}

// DnlSaveBuildingLevel mirrors SaveUserBuildingLevel:按 (type,x,y) 改等级,没有记录返回 false。
func (s *Store) DnlSaveBuildingLevel(ctx context.Context, role int64, typ, x, y, level uint32) (bool, error) {
	if role <= 0 {
		return false, nil
	}
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE dnl_buildings SET level=? WHERE character_id=? AND x=? AND y=? AND (kind=? OR ?=0)`, level, role, x, y, typ, typ)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DnlFindBuildingForUpgrade mirrors TryFindUserBuildingForUpgrade:
// 依次按主坐标、备用坐标、同类型兜底查建筑。
func (s *Store) DnlFindBuildingForUpgrade(ctx context.Context, role int64, x1, y1, x2, y2, reqType uint32) (uint32, uint32, uint32, uint32, bool) {
	all, err := s.DnlUserBuildings(ctx, role)
	if err != nil {
		return 0, 0, 0, 0, false
	}
	for pass := 0; pass < 3; pass++ {
		px, py := x1, y1
		if pass == 1 {
			px, py = x2, y2
		}
		if pass < 2 && px == 0 && py == 0 {
			continue
		}
		var best *DnlBuilding
		for i := range all {
			b := &all[i]
			if pass < 2 {
				if b.X != px || b.Y != py {
					continue
				}
				if b.Type == reqType {
					best = b
					break
				}
				if best == nil {
					best = b
				}
			} else {
				if b.Type != reqType || reqType == 0 {
					continue
				}
				if best == nil {
					best = b
				}
			}
		}
		if best != nil {
			return best.Type, best.X, best.Y, best.Level, true
		}
	}
	return 0, 0, 0, 0, false
}

// DnlLandmarkPos mirrors GetLandmarkPos:默认初始位置 (9,3)。
func (s *Store) DnlLandmarkPos(ctx context.Context, role int64) (uint32, uint32, error) {
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return 0, 0, err
	}
	var x, y uint32
	err := s.db.QueryRowContext(ctx, `SELECT x,y FROM dnl_landmark WHERE character_id=?`, role).Scan(&x, &y)
	if err == sql.ErrNoRows {
		return 9, 3, nil
	}
	return x, y, err
}

// DnlSetLandmarkPos mirrors SetLandmarkPos.
func (s *Store) DnlSetLandmarkPos(ctx context.Context, role int64, x, y uint32) error {
	if role <= 0 {
		return nil
	}
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO dnl_landmark(character_id,x,y) VALUES(?,?,?)
		ON CONFLICT(character_id) DO UPDATE SET x=excluded.x, y=excluded.y`, role, x, y)
	return err
}

// DnlTheme mirrors LoadTheme:默认 (背景 10, 地板 10, 天气 9)。
func (s *Store) DnlTheme(ctx context.Context, role int64) (background, tile, weather int, err error) {
	if err = s.openDnlBuildSchema(ctx); err != nil {
		return
	}
	err = s.db.QueryRowContext(ctx, `SELECT background,tile,weather FROM dnl_theme WHERE character_id=?`, role).Scan(&background, &tile, &weather)
	if err == sql.ErrNoRows {
		return 10, 10, 9, nil
	}
	return
}

// DnlSaveTheme mirrors SaveTheme.
func (s *Store) DnlSaveTheme(ctx context.Context, role int64, background, tile, weather int) error {
	if role <= 0 {
		return nil
	}
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO dnl_theme(character_id,background,tile,weather) VALUES(?,?,?,?)
		ON CONFLICT(character_id) DO UPDATE SET background=excluded.background, tile=excluded.tile, weather=excluded.weather`,
		role, background, tile, weather)
	return err
}

// DnlRecordDecoration mirrors RecordPlacedDecoration:同格覆盖,index 必须在 1..91。
func (s *Store) DnlRecordDecoration(ctx context.Context, role int64, index, x, y uint32) error {
	if role <= 0 || index < 1 || index > 91 {
		return nil
	}
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM dnl_decorations WHERE character_id=? AND x=? AND y=?`, role, x, y); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO dnl_decorations(character_id,obj_index,x,y) VALUES(?,?,?,?)`, role, index, x, y); err != nil {
		return err
	}
	return tx.Commit()
}

// DnlMoveDecoration mirrors MoveUserDecoration:先清目标格重复,再改记录,
// 记录不匹配时按原坐标兜底,仍无记录则补一条。
func (s *Store) DnlMoveDecoration(ctx context.Context, role int64, index, fromX, fromY, toX, toY uint32) (bool, error) {
	if role <= 0 || index < 1 || index > 91 {
		return false, nil
	}
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM dnl_decorations WHERE character_id=? AND x=? AND y=? AND NOT (obj_index=? AND x=? AND y=?)`, role, toX, toY, index, fromX, fromY); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE dnl_decorations SET x=?, y=? WHERE character_id=? AND obj_index=? AND x=? AND y=?`, toX, toY, role, index, fromX, fromY)
	if err != nil {
		return false, err
	}
	moved := false
	if n, _ := res.RowsAffected(); n > 0 {
		moved = true
	}
	if !moved {
		res, err = tx.ExecContext(ctx, `UPDATE dnl_decorations SET obj_index=?, x=?, y=? WHERE character_id=? AND x=? AND y=?`, index, toX, toY, role, fromX, fromY)
		if err != nil {
			return false, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			moved = true
		}
	}
	if !moved {
		if _, err = tx.ExecContext(ctx, `INSERT INTO dnl_decorations(character_id,obj_index,x,y) VALUES(?,?,?,?)
			ON CONFLICT(character_id,x,y) DO UPDATE SET obj_index=excluded.obj_index`, role, index, toX, toY); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

// DnlRemoveDecorationAt mirrors RemoveUserDecoration。
func (s *Store) DnlRemoveDecorationAt(ctx context.Context, role int64, x, y uint32) (uint32, bool, error) {
	if role <= 0 {
		return 0, false, nil
	}
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return 0, false, err
	}
	var index uint32
	err := s.db.QueryRowContext(ctx, `SELECT obj_index FROM dnl_decorations WHERE character_id=? AND x=? AND y=?`, role, x, y).Scan(&index)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if _, err = s.db.ExecContext(ctx, `DELETE FROM dnl_decorations WHERE character_id=? AND x=? AND y=?`, role, x, y); err != nil {
		return 0, false, err
	}
	return index, true, nil
}

// DnlDecorations mirrors ReadUserDecorations。
func (s *Store) DnlDecorations(ctx context.Context, role int64) ([]DnlDecoration, error) {
	if err := s.openDnlBuildSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT obj_index,x,y FROM dnl_decorations WHERE character_id=? AND obj_index BETWEEN 1 AND 91 ORDER BY x,y`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DnlDecoration
	for rows.Next() {
		var d DnlDecoration
		if err = rows.Scan(&d.Index, &d.X, &d.Y); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// 家园城镇入口(CN2081/CN2079/CN2087)需要的补充查询
// ---------------------------------------------------------------------------

// DnlGatherCollected mirrors ReadGatherCollectedInternal:读取指定波次已采点位。
func (s *Store) DnlGatherCollected(ctx context.Context, role int64, wave uint32) (map[byte]bool, error) {
	out := map[byte]bool{}
	if role <= 0 {
		return out, nil
	}
	if err := s.openDnlGatherSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT slot FROM dnl_gather_collected WHERE character_id=? AND wave=?`, role, int64(wave))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var slot int
		if err = rows.Scan(&slot); err != nil {
			return nil, err
		}
		if slot >= 0 && slot <= 255 {
			out[byte(slot)] = true
		}
	}
	return out, rows.Err()
}

const dnlThemeOwnedSchema = `CREATE TABLE IF NOT EXISTS dnl_theme_owned(
	character_id INTEGER NOT NULL, kind INTEGER NOT NULL, linked INTEGER NOT NULL,
	PRIMARY KEY(character_id,kind,linked))`

// dnlThemeEffectItems 是天气特效外观素材 10326xxx -> linked(C# EffectItemToLinked)。
var dnlThemeEffectItems = map[uint32]byte{
	10326201: 1, 10326196: 2, 10326199: 4, 10326200: 5,
	10326197: 6, 10326198: 7, 10326194: 9, 10326195: 10,
}

// DnlThemeItemKind mirrors Cn115DnlThemeUnlocks.TryMapItemToTheme:
// 返回 (kind, linked, ok)。kind: 0=地面 1=背景 2=天气特效。
func DnlThemeItemKind(itemID uint32) (int, byte, bool) {
	switch {
	case itemID >= 10326104 && itemID <= 10326113:
		return 0, byte(itemID - 10326103), true
	case itemID >= 10326115 && itemID <= 10326130:
		return 1, byte(itemID - 10326114), true
	}
	if linked, ok := dnlThemeEffectItems[itemID]; ok {
		return 2, linked, true
	}
	return -1, 0, false
}

// DnlThemeUnlocks mirrors Cn115DnlThemeUnlocks.BuildUnlockBody:返回已解锁的三段
// (地面/背景/天气特效),并把材料袋中已持有的外观素材合并进 dnl_theme_owned。
func (s *Store) DnlThemeUnlocks(ctx context.Context, role int64) (tiles, backgrounds, effects []byte, err error) {
	if err = s.openDnlSchema(ctx); err != nil {
		return nil, nil, nil, err
	}
	if _, err = s.db.ExecContext(ctx, dnlThemeOwnedSchema); err != nil {
		return nil, nil, nil, err
	}
	var sets [3]map[byte]bool
	for i := range sets {
		sets[i] = map[byte]bool{}
	}
	rows, qerr := s.db.QueryContext(ctx, `SELECT kind,linked FROM dnl_theme_owned WHERE character_id=?`, role)
	if qerr != nil {
		return nil, nil, nil, qerr
	}
	for rows.Next() {
		var kind, linked int
		if e := rows.Scan(&kind, &linked); e != nil {
			rows.Close()
			return nil, nil, nil, e
		}
		if kind >= 0 && kind < 3 && linked >= 1 && linked <= 64 {
			sets[kind][byte(linked)] = true
		}
	}
	if e := rows.Err(); e != nil {
		rows.Close()
		return nil, nil, nil, e
	}
	rows.Close()
	if bag, berr := s.DnlMaterialBag(ctx); berr == nil {
		type owned struct {
			kind   int
			linked byte
		}
		var merged []owned
		for item := range bag {
			kind, linked, ok := DnlThemeItemKind(item)
			if !ok || sets[kind][linked] {
				continue
			}
			sets[kind][linked] = true
			merged = append(merged, owned{kind, linked})
		}
		for _, o := range merged {
			_, _ = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO dnl_theme_owned(character_id,kind,linked) VALUES(?,?,?)`, role, o.kind, int(o.linked))
		}
	}
	sortLinked := func(set map[byte]bool) []byte {
		out := make([]byte, 0, len(set))
		for v := 1; v <= 64; v++ {
			if set[byte(v)] {
				out = append(out, byte(v))
			}
		}
		return out
	}
	return sortLinked(sets[0]), sortLinked(sets[1]), sortLinked(sets[2]), nil
}

// DnlLearnedRecipes 返回已学工坊设计图(按配方号升序)。
func (s *Store) DnlLearnedRecipes(ctx context.Context, role int64) ([]uint32, error) {
	if err := s.openDnlSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT recipe_no FROM dnl_recipes WHERE character_id=? ORDER BY recipe_no`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uint32
	for rows.Next() {
		var no uint32
		if err = rows.Scan(&no); err != nil {
			return nil, err
		}
		out = append(out, no)
	}
	return out, rows.Err()
}
