package characters

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
)

// 56.7.15 冒险团(Explorer Club)的账号级持久化。字段模型与 C# 参考实现
// SqliteExplorerStore 对齐:冒险团经验 = 该账号下所有角色历史最高经验之和;
// 商店积分按月(UTC+8 减 6 小时)重置;图鉴为账号级两本书。
const localExplorerAccount = "local-stage1"

type ExplorerShopRule struct {
	Shop               byte
	Maximum            uint32
	ExperiencePerPoint uint32
	PointsPerStep      uint32
	ResetPoints        bool
}

type ExplorerAccountState struct {
	Name       []byte
	Experience uint64
	Wallets    map[byte][2]uint32
	Purchases  map[uint32]uint32
}

type ExplorerBookGroup struct {
	Id       uint32
	Items    []uint32
	Required int
}

// ExplorerPeriod 返回商店积分周期 YYYYMM:北京时间当天 06:00 切换。
func ExplorerPeriod(now time.Time) string {
	cst := now.UTC().In(time.FixedZone("CST", 8*3600)).Add(-6 * time.Hour)
	return cst.Format("200601")
}

func (s *Store) openExplorerSchema(ctx context.Context) error {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS explorer_account(account TEXT PRIMARY KEY, name BLOB NOT NULL DEFAULT X'')`,
		`CREATE TABLE IF NOT EXISTS explorer_wallet(account TEXT NOT NULL, shop INTEGER NOT NULL, period TEXT NOT NULL, points INTEGER NOT NULL DEFAULT 0, remainder INTEGER NOT NULL DEFAULT 0, checkpoint INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(account,shop))`,
		`CREATE TABLE IF NOT EXISTS explorer_purchase(account TEXT NOT NULL, shop INTEGER NOT NULL, item INTEGER NOT NULL, period TEXT NOT NULL, quantity INTEGER NOT NULL, PRIMARY KEY(account,shop,item,period))`,
		`CREATE TABLE IF NOT EXISTS explorer_receipt(account TEXT NOT NULL, operation TEXT NOT NULL, character_id INTEGER NOT NULL, shop INTEGER NOT NULL, item INTEGER NOT NULL, quantity INTEGER NOT NULL, cost INTEGER NOT NULL, period TEXT NOT NULL, PRIMARY KEY(account,operation))`,
		`CREATE TABLE IF NOT EXISTS explorer_character(account TEXT NOT NULL, job INTEGER NOT NULL, growth INTEGER NOT NULL, character_id INTEGER NOT NULL, PRIMARY KEY(account,job,growth), UNIQUE(account,character_id))`,
		`CREATE TABLE IF NOT EXISTS explorer_collection_item(account TEXT NOT NULL, book INTEGER NOT NULL, item INTEGER NOT NULL, PRIMARY KEY(account,book,item))`,
		`CREATE TABLE IF NOT EXISTS explorer_collection_group(account TEXT NOT NULL, book INTEGER NOT NULL, group_id INTEGER NOT NULL, PRIMARY KEY(account,book,group_id))`,
		`CREATE TABLE IF NOT EXISTS explorer_collection_receipt(account TEXT NOT NULL, operation TEXT NOT NULL, character_id INTEGER NOT NULL, book INTEGER NOT NULL, slot INTEGER NOT NULL, item INTEGER NOT NULL, PRIMARY KEY(account,operation))`,
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) explorerEnsureAccountTx(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO explorer_account(account) VALUES(?)`, localExplorerAccount)
	return err
}

// ExplorerAccountExperience 返回冒险团累计经验:该账号下所有角色经验总和。
// C# 侧由 account_explorer_contribution 保存每角色历史最高经验,角色经验只
// 增不减,因此这里直接合计 experience.total 等价。
func (s *Store) ExplorerAccountExperience(ctx context.Context) (uint64, error) {
	return explorerAccountExperienceQuery(ctx, s.db)
}

type explorerQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func explorerAccountExperienceQuery(ctx context.Context, q explorerQuerier) (uint64, error) {
	var total int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(COALESCE(e.total,0)),0) FROM characters c LEFT JOIN experience e ON e.character_id=c.id WHERE c.account=?`, localExplorerAccount).Scan(&total)
	if err != nil {
		return 0, err
	}
	if total < 0 {
		total = 0
	}
	return uint64(total), nil
}

// ExplorerState 读取并同步账号的冒险团状态(商店钱包按经验规则结算)。
func (s *Store) ExplorerState(ctx context.Context, rules []ExplorerShopRule, period string) (ExplorerAccountState, error) {
	var out ExplorerAccountState
	if err := s.openExplorerSchema(ctx); err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = s.explorerEnsureAccountTx(ctx, tx); err != nil {
		return out, err
	}
	exp, err := explorerAccountExperienceQuery(ctx, tx)
	if err != nil {
		return out, err
	}
	out.Experience = exp
	if err = tx.QueryRowContext(ctx, `SELECT name FROM explorer_account WHERE account=?`, localExplorerAccount).Scan(&out.Name); err != nil {
		return out, err
	}
	out.Wallets = make(map[byte][2]uint32, len(rules))
	earned := int64(exp)
	for _, rule := range rules {
		points, remainder, checkpoint, walletPeriod, err := syncExplorerWalletTx(ctx, tx, rule, earned, period)
		if err != nil {
			return out, err
		}
		_ = walletPeriod
		out.Wallets[rule.Shop] = [2]uint32{points, remainder}
		_ = checkpoint
	}
	rows, err := tx.QueryContext(ctx, `SELECT item,SUM(quantity) FROM explorer_purchase WHERE account=? AND period=? GROUP BY item`, localExplorerAccount, period)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.Purchases = map[uint32]uint32{}
	for rows.Next() {
		var item, qty uint32
		if err = rows.Scan(&item, &qty); err != nil {
			return out, err
		}
		out.Purchases[item] = qty
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func syncExplorerWalletTx(ctx context.Context, tx *sql.Tx, rule ExplorerShopRule, earned int64, period string) (uint32, uint32, int64, string, error) {
	points, remainder := int64(0), int64(0)
	checkpoint := int64(0)
	walletPeriod := period
	err := tx.QueryRowContext(ctx, `SELECT points,remainder,checkpoint,period FROM explorer_wallet WHERE account=? AND shop=?`, localExplorerAccount, rule.Shop).Scan(&points, &remainder, &checkpoint, &walletPeriod)
	if err != nil && err != sql.ErrNoRows {
		return 0, 0, 0, "", err
	}
	if err == sql.ErrNoRows {
		points, remainder, checkpoint, walletPeriod = 0, 0, 0, period
	}
	if walletPeriod != period && rule.ResetPoints {
		points, remainder, checkpoint = 0, 0, earned
	}
	if rule.ExperiencePerPoint != 0 && earned > checkpoint {
		delta := earned - checkpoint + remainder
		points += (delta / int64(rule.ExperiencePerPoint)) * int64(rule.PointsPerStep)
		if points > int64(rule.Maximum) {
			points = int64(rule.Maximum)
		}
		remainder = delta % int64(rule.ExperiencePerPoint)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO explorer_wallet(account,shop,period,points,remainder,checkpoint) VALUES(?,?,?,?,?,?) ON CONFLICT(account,shop) DO UPDATE SET period=excluded.period,points=excluded.points,remainder=excluded.remainder,checkpoint=excluded.checkpoint`,
		localExplorerAccount, rule.Shop, period, points, remainder, earned); err != nil {
		return 0, 0, 0, "", err
	}
	return uint32(points), uint32(remainder), checkpoint, walletPeriod, nil
}

// ExplorerBook 返回账号某本图鉴(0=怪物卡片,1=装备)的已登记物品与已完成组。
func (s *Store) ExplorerBook(ctx context.Context, book uint32) (items, groups []uint32, err error) {
	if book > 1 {
		return nil, nil, fmt.Errorf("invalid explorer book %d", book)
	}
	if err = s.openExplorerSchema(ctx); err != nil {
		return nil, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT item FROM explorer_collection_item WHERE account=? AND book=? ORDER BY item`, localExplorerAccount, book)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var item uint32
		if err = rows.Scan(&item); err != nil {
			rows.Close()
			return nil, nil, err
		}
		items = append(items, item)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT group_id FROM explorer_collection_group WHERE account=? AND book=? ORDER BY group_id`, localExplorerAccount, book)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var group uint32
		if err = rows.Scan(&group); err != nil {
			return nil, nil, err
		}
		groups = append(groups, group)
	}
	return items, groups, rows.Err()
}

func (s *Store) ExplorerRegisteredCharacters(ctx context.Context) ([]int64, error) {
	if err := s.openExplorerSchema(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT character_id FROM explorer_character WHERE account=? ORDER BY job,growth`, localExplorerAccount)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ExplorerRegisterCharacter 登记某职业分支的代表角色;同一分支只保留一个,
// 同一角色不能在两个分支同时登记(与 C# 的组合主键/唯一索引一致)。
func (s *Store) ExplorerRegisterCharacter(ctx context.Context, characterID int64, job, growth byte) (bool, error) {
	if err := s.openExplorerSchema(ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err = s.explorerEnsureAccountTx(ctx, tx); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM explorer_character WHERE account=? AND character_id=? AND (job<>? OR growth<>?)`, localExplorerAccount, characterID, job, growth); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO explorer_character(account,job,growth,character_id) VALUES(?,?,?,?) ON CONFLICT(account,job,growth) DO UPDATE SET character_id=excluded.character_id`, localExplorerAccount, job, growth, characterID)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return false, nil
	}
	return true, tx.Commit()
}

func (s *Store) ExplorerRemoveCharacter(ctx context.Context, job, growth byte) (bool, error) {
	if err := s.openExplorerSchema(ctx); err != nil {
		return false, err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM explorer_character WHERE account=? AND job=? AND growth=?`, localExplorerAccount, job, growth); err != nil {
		return false, err
	}
	return true, nil
}

// ExplorerRegisterBook 在单个事务里完成图鉴登记:按需消耗背包格物品、写入
// 账号级图鉴物品/完成组、把新完成组的奖励通过"冒险团"邮件寄出,并写幂等回执。
// status: applied / already / invalid / unsupported。
func (s *Store) ExplorerRegisterBook(ctx context.Context, role int64, source, operation string, book, slot uint32, consume bool, now int64, groups []ExplorerBookGroup, resolve func(uint32) (uint32, bool), rewards func(groupID uint32) ([]MailAttachment, bool)) (string, uint32, error) {
	if book > 1 || slot > 32767 || operation == "" {
		return "invalid", 0, nil
	}
	if err := s.openExplorerSchema(ctx); err != nil {
		return "", 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, err
	}
	defer tx.Rollback()
	if err = s.explorerEnsureAccountTx(ctx, tx); err != nil {
		return "", 0, err
	}
	// 幂等回执:重复请求返回同一次结果。
	var oldChar int64
	var oldBook, oldSlot, oldItem uint32
	err = tx.QueryRowContext(ctx, `SELECT character_id,book,slot,item FROM explorer_collection_receipt WHERE account=? AND operation=?`, localExplorerAccount, operation).Scan(&oldChar, &oldBook, &oldSlot, &oldItem)
	if err == nil {
		if oldChar == role && oldBook == book && oldSlot == slot {
			return "already", oldItem, nil
		}
		return "invalid", 0, nil
	}
	if err != sql.ErrNoRows {
		return "", 0, err
	}
	// 背包空格(space=0)上的实际物品决定可登记的模板号,不信任客户端编号。
	// 装备在 items 表,可堆叠物品(怪物卡片等)在 stackable_items 表,两表的
	// 格号段互不重叠,这里按格号依次查找。
	var template uint32
	var quantity uint32
	stackable := false
	err = tx.QueryRowContext(ctx, `SELECT template FROM items WHERE character_id=? AND space=0 AND slot=?`, role, slot).Scan(&template)
	if err == sql.ErrNoRows {
		err = tx.QueryRowContext(ctx, `SELECT template,quantity FROM stackable_items WHERE character_id=? AND slot=?`, role, slot).Scan(&template, &quantity)
		if err == nil {
			stackable = true
		}
	} else if err == nil {
		quantity = 1
	}
	if err != nil {
		if err == sql.ErrNoRows {
			return "invalid", 0, nil
		}
		return "", 0, err
	}
	canonical, ok := resolve(template)
	if !ok || canonical == 0 {
		return "invalid", 0, nil
	}
	previous := map[uint32]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT item FROM explorer_collection_item WHERE account=? AND book=?`, localExplorerAccount, book)
	if err != nil {
		return "", 0, err
	}
	for rows.Next() {
		var item uint32
		if err = rows.Scan(&item); err != nil {
			rows.Close()
			return "", 0, err
		}
		previous[item] = true
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return "", 0, err
	}
	if previous[canonical] {
		if err = saveExplorerBookReceiptTx(ctx, tx, role, operation, book, slot, canonical); err != nil {
			return "", 0, err
		}
		return "already", canonical, tx.Commit()
	}
	previousGroups := map[uint32]bool{}
	rows, err = tx.QueryContext(ctx, `SELECT group_id FROM explorer_collection_group WHERE account=? AND book=?`, localExplorerAccount, book)
	if err != nil {
		return "", 0, err
	}
	for rows.Next() {
		var group uint32
		if err = rows.Scan(&group); err != nil {
			rows.Close()
			return "", 0, err
		}
		previousGroups[group] = true
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return "", 0, err
	}
	owned := map[uint32]bool{canonical: true}
	for item := range previous {
		owned[item] = true
	}
	type completedGroup struct {
		group uint32
		items []MailAttachment
	}
	var completed []completedGroup
	for _, g := range groups {
		if previousGroups[g.Id] {
			continue
		}
		count := 0
		for _, item := range g.Items {
			if owned[item] {
				count++
			}
		}
		if count < g.Required {
			continue
		}
		attachments, supported := rewards(g.Id)
		if !supported {
			return "unsupported", 0, nil
		}
		completed = append(completed, completedGroup{group: g.Id, items: attachments})
	}
	if consume {
		switch {
		case stackable && quantity > 1:
			if _, err = tx.ExecContext(ctx, `UPDATE stackable_items SET quantity=quantity-1 WHERE character_id=? AND slot=? AND quantity>1`, role, slot); err != nil {
				return "", 0, err
			}
		case stackable:
			if _, err = tx.ExecContext(ctx, `DELETE FROM stackable_items WHERE character_id=? AND slot=?`, role, slot); err != nil {
				return "", 0, err
			}
		default:
			if _, err = tx.ExecContext(ctx, `DELETE FROM items WHERE character_id=? AND space=0 AND slot=?`, role, slot); err != nil {
				return "", 0, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO explorer_collection_item(account,book,item) VALUES(?,?,?)`, localExplorerAccount, book, canonical); err != nil {
		return "", 0, err
	}
	for _, c := range completed {
		for i, a := range c.items {
			key := fmt.Sprintf("explorer-book:%s:%d:%d", operation, c.group, i)
			if err = queueExplorerMailTx(ctx, tx, role, key, "冒险团图鉴奖励", now, a); err != nil {
				return "", 0, err
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO explorer_collection_group(account,book,group_id) VALUES(?,?,?)`, localExplorerAccount, book, c.group); err != nil {
			return "", 0, err
		}
	}
	if book == 1 {
		// 旧版按角色的 adventure_collection 表仍被"登记装备"类任务读取(quest
		// 21651 等),这里同步写一份,保证任务进度随新图鉴一起推进。
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS adventure_collection(character_id INTEGER NOT NULL,source TEXT NOT NULL,space INTEGER NOT NULL,kind INTEGER NOT NULL,template INTEGER NOT NULL,PRIMARY KEY(character_id,source,space,kind,template))`); err != nil {
			return "", 0, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO adventure_collection(character_id,source,space,kind,template) VALUES(?,?,1,0,?)`, role, source, canonical); err != nil {
			return "", 0, err
		}
	}
	if err = saveExplorerBookReceiptTx(ctx, tx, role, operation, book, slot, canonical); err != nil {
		return "", 0, err
	}
	return "applied", canonical, tx.Commit()
}

func saveExplorerBookReceiptTx(ctx context.Context, tx *sql.Tx, role int64, operation string, book, slot, item uint32) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO explorer_collection_receipt(account,operation,character_id,book,slot,item) VALUES(?,?,?,?,?,?)`, localExplorerAccount, operation, role, book, slot, item)
	return err
}

func queueExplorerMailTx(ctx context.Context, tx *sql.Tx, role int64, key, body string, created int64, a MailAttachment) error {
	payload, err := json.Marshal(MailAssets{Items: []MailAttachment{a}})
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO mail_text_v106(sender_id,recipient_id,sender_name,body,created,state,request_key) VALUES(?,?,?,?,?,1,?)`, role, role, "冒险团", body, created, key)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO mail_assets_v109(mail_id,payload) VALUES(?,?)`, id, string(payload))
	return err
}

// ExplorerPurchase 结算一次冒险团商店购买。status: applied / replayed /
// invalid / level / funds / limit / inventory。
func (s *Store) ExplorerPurchase(ctx context.Context, role int64, operation, period string, shop byte, item, quantity, price, limit uint32, requiredExperience uint64, rule ExplorerShopRule, now int64, attachment func(quantity uint32) (MailAttachment, bool)) (string, error) {
	if rule.Shop != shop || operation == "" || item == 0 || quantity == 0 {
		return "invalid", nil
	}
	if err := s.openExplorerSchema(ctx); err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if err = s.explorerEnsureAccountTx(ctx, tx); err != nil {
		return "", err
	}
	var oldChar int64
	var oldShop byte
	var oldItem, oldQty uint32
	err = tx.QueryRowContext(ctx, `SELECT character_id,shop,item,quantity FROM explorer_receipt WHERE account=? AND operation=?`, localExplorerAccount, operation).Scan(&oldChar, &oldShop, &oldItem, &oldQty)
	if err == nil {
		if oldChar == role && oldShop == shop && oldItem == item && oldQty == quantity {
			return "replayed", nil
		}
		return "invalid", nil
	}
	if err != sql.ErrNoRows {
		return "", err
	}
	earned, err := explorerAccountExperienceQuery(ctx, tx)
	if err != nil {
		return "", err
	}
	if earned < requiredExperience {
		return "level", nil
	}
	if _, _, _, _, err = syncExplorerWalletTx(ctx, tx, rule, int64(earned), period); err != nil {
		return "", err
	}
	var used uint64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(quantity),0) FROM explorer_purchase WHERE account=? AND item=? AND period=?`, localExplorerAccount, item, period).Scan(&used); err != nil {
		return "", err
	}
	if used+uint64(quantity) > uint64(limit) {
		return "limit", nil
	}
	cost := int64(price) * int64(quantity)
	res, err := tx.ExecContext(ctx, `UPDATE explorer_wallet SET points=points-? WHERE account=? AND shop=? AND points>=?`, cost, localExplorerAccount, shop, cost)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "funds", nil
	}
	a, ok := attachment(quantity)
	if !ok {
		return "inventory", nil
	}
	// C# Cn115ExplorerClub.Purchase 用 Cn115StackGrantPlanner.Plan 把商品直接
	// 放进角色背包(不走邮件),成功后推送背包快照。这里在同一事务里复用
	// placeEquipment / placeStackable 落位;放不下按 C# 的
	// ExplorerPurchaseStatus.Inventory 处理——整单回滚,积分不扣。
	occupied, err := usedBagSlots(ctx, tx, role)
	if err != nil {
		return "", err
	}
	origin := "explorer-purchase:" + operation
	if a.Equipment {
		if a.Count != 1 {
			return "inventory", nil
		}
		if _, err = placeEquipment(ctx, tx, role, a.Template, a.Durability, origin, occupied); err != nil {
			return "inventory", nil
		}
	} else {
		slotMin, slotMax, ok := catalog.StackableSlotRange(a.Kind)
		if !ok {
			return "inventory", nil
		}
		if _, err = placeStackable(ctx, tx, role, a.Template, a.Count, a.StackLimit, slotMin, slotMax, occupied); err != nil {
			return "inventory", nil
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO explorer_purchase(account,shop,item,period,quantity) VALUES(?,?,?,?,?) ON CONFLICT(account,shop,item,period) DO UPDATE SET quantity=quantity+excluded.quantity`, localExplorerAccount, shop, item, period, quantity); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO explorer_receipt(account,operation,character_id,shop,item,quantity,cost,period) VALUES(?,?,?,?,?,?,?,?)`, localExplorerAccount, operation, role, shop, item, quantity, cost, period); err != nil {
		return "", err
	}
	return "applied", tx.Commit()
}
