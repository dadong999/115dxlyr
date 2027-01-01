package characters

import (
	"context"
	"database/sql"
	"fmt"
)

// 56.7.15 resources flagged [stack in account inventory] in their PVF script
// (微光灵魂 10415190 / 光辉灵魂 10415191) are not part of the 17 fixed
// space-36 shared-material rows. C# routes them to the account inventory
// (space 44, slots 0..63) when AccountCommonItemsEnabled is on, and the
// client sidebar reads their counts from the space-44 list snapshot.
const (
	AccountInventorySpaceCN     = 44
	AccountInventoryFirstSlotCN = 0
	AccountInventoryLastSlotCN  = 63
)

var accountInventorySoulIDsCN = [...]uint32{10415190, 10415191}

// IsAccountInventorySoulCN reports whether template is one of the 56.7.15
// souls stored in the account inventory (space 44).
func IsAccountInventorySoulCN(template uint32) bool {
	for _, id := range accountInventorySoulIDsCN {
		if id == template {
			return true
		}
	}
	return false
}

// AccountInventoryItemCN is one space-44 row: 212-byte record with the slot at
// +0, the template at +2 and the quantity at +6 (InventoryListCn115).
type AccountInventoryItemCN struct {
	Slot     uint16
	Template uint32
	Quantity uint32
}

// AccountInventoryCN returns the account's non-empty space-44 rows ordered by
// slot. It never fails on a save created before the table existed: the table
// is ensured by openSharedMaterialsCN.
func (s *Store) AccountInventoryCN(ctx context.Context, role int64) ([]AccountInventoryItemCN, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slot,template,quantity FROM account_inventory_items_cn
		WHERE account=(SELECT account FROM characters WHERE id=?) AND quantity>0 ORDER BY slot`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccountInventoryItemCN
	for rows.Next() {
		var it AccountInventoryItemCN
		if err = rows.Scan(&it.Slot, &it.Template, &it.Quantity); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// CreditAccountInventoryCN adds count of a space-44 soul to the account of
// role. It stacks onto the existing row for the template or uses the first
// free slot 0..63.
func (s *Store) CreditAccountInventoryCN(ctx context.Context, role int64, template, count uint32) (AccountInventoryItemCN, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AccountInventoryItemCN{}, err
	}
	defer tx.Rollback()
	var account string
	if err = tx.QueryRowContext(ctx, `SELECT account FROM characters WHERE id=?`, role).Scan(&account); err != nil {
		return AccountInventoryItemCN{}, err
	}
	item, err := creditAccountInventoryCN(ctx, tx, account, template, count)
	if err != nil {
		return AccountInventoryItemCN{}, err
	}
	if err = tx.Commit(); err != nil {
		return AccountInventoryItemCN{}, err
	}
	return item, nil
}

// creditAccountInventoryCN credits one account inside an existing transaction.
func creditAccountInventoryCN(ctx context.Context, tx *sql.Tx, account string, template, count uint32) (AccountInventoryItemCN, error) {
	if !IsAccountInventorySoulCN(template) || count == 0 {
		return AccountInventoryItemCN{}, fmt.Errorf("invalid account inventory credit %d x%d", template, count)
	}
	item := AccountInventoryItemCN{Template: template}
	var slot uint16
	var quantity uint32
	err := tx.QueryRowContext(ctx, `SELECT slot,quantity FROM account_inventory_items_cn
		WHERE account=? AND template=? ORDER BY slot LIMIT 1`, account, template).Scan(&slot, &quantity)
	if err == nil {
		if count > ^uint32(0)-quantity {
			return AccountInventoryItemCN{}, fmt.Errorf("account inventory %d overflow", template)
		}
		err = tx.QueryRowContext(ctx, `UPDATE account_inventory_items_cn SET quantity=quantity+?
			WHERE account=? AND slot=? RETURNING quantity`, count, account, slot).Scan(&quantity)
		if err != nil {
			return AccountInventoryItemCN{}, err
		}
		item.Slot, item.Quantity = slot, quantity
		return item, nil
	}
	if err != sql.ErrNoRows {
		return AccountInventoryItemCN{}, err
	}
	for s := AccountInventoryFirstSlotCN; s <= AccountInventoryLastSlotCN; s++ {
		var used int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM account_inventory_items_cn WHERE account=? AND slot=?`, account, s).Scan(&used); err != nil {
			return AccountInventoryItemCN{}, err
		}
		if used != 0 {
			continue
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO account_inventory_items_cn(account,slot,template,quantity) VALUES(?,?,?,?)`, account, s, template, count); err != nil {
			return AccountInventoryItemCN{}, err
		}
		item.Slot, item.Quantity = uint16(s), count
		return item, nil
	}
	return AccountInventoryItemCN{}, fmt.Errorf("account inventory is full")
}

// migrateAccountInventorySoulsCN folds legacy balances into space 44:
//   - rows earlier Go builds stored in account_materials_cn (space 36) for the
//     two account-inventory souls;
//   - carried stackable_items of those templates (box/quest rewards granted to
//     the bag before the [stack in account inventory] rule was honoured).
//
// It is idempotent: migrated source rows are deleted in the same transaction.
func migrateAccountInventorySoulsCN(ctx context.Context, tx *sql.Tx) error {
	type legacyRow struct {
		account  string
		template uint32
		quantity uint32
	}
	rows, err := tx.QueryContext(ctx, `SELECT account,template,quantity FROM account_materials_cn
		WHERE template IN (10415190,10415191) ORDER BY account,template`)
	if err != nil {
		return err
	}
	var legacy []legacyRow
	for rows.Next() {
		var r legacyRow
		if err = rows.Scan(&r.account, &r.template, &r.quantity); err != nil {
			rows.Close()
			return err
		}
		legacy = append(legacy, r)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, r := range legacy {
		if _, err = creditAccountInventoryCN(ctx, tx, r.account, r.template, r.quantity); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM account_materials_cn WHERE account=? AND template=?`, r.account, r.template); err != nil {
			return err
		}
	}
	type bagRow struct {
		account     string
		characterID int64
		slot        int
		template    uint32
		quantity    uint32
	}
	bagRows, err := tx.QueryContext(ctx, `SELECT c.account,i.character_id,i.slot,i.template,i.quantity
		FROM stackable_items i JOIN characters c ON c.id=i.character_id
		WHERE i.template IN (10415190,10415191) ORDER BY i.character_id,i.slot`)
	if err != nil {
		return err
	}
	var stacks []bagRow
	for bagRows.Next() {
		var r bagRow
		if err = bagRows.Scan(&r.account, &r.characterID, &r.slot, &r.template, &r.quantity); err != nil {
			bagRows.Close()
			return err
		}
		stacks = append(stacks, r)
	}
	if err = bagRows.Close(); err != nil {
		return err
	}
	if err = bagRows.Err(); err != nil {
		return err
	}
	for _, r := range stacks {
		if _, err = creditAccountInventoryCN(ctx, tx, r.account, r.template, r.quantity); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO material_migration_cn(account,character_id,slot,template,quantity) VALUES(?,?,?,?,?)`,
			r.account, r.characterID, r.slot, r.template, r.quantity); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=?`,
			r.characterID, r.slot, r.template); err != nil {
			return err
		}
	}
	return nil
}
