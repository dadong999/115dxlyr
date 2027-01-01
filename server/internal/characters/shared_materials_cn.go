package characters

import (
	"context"
	"database/sql"
	"fmt"
)

// CN uses list 36 for display and main-list addresses 363..379 for costs.
// The order is part of the client protocol, not the numerical item order.
// C# SqliteAccountMaterialStore.ItemIds has exactly these 17 entries.
// 10415190(微光灵魂)、10415191(光辉灵魂) carry [stack in account inventory]
// in 56.7.15 and therefore live in the account inventory (space 44), not in
// space 36; see account_inventory_cn.go.
const FirstSharedMaterialSlotCN = 363

var sharedMaterialIDsCN = [...]uint32{
	3033, 3034, 3035, 3036, 3037, 3262,
	10100115, 10100116, 10099773, 10099774, 10099775, 10158124,
	10361512, 10361513, 10361514, 10361515, 10361516,
}

type MaterialBalancesCN [len(sharedMaterialIDsCN)]uint32

func SharedMaterialIDsCN() [len(sharedMaterialIDsCN)]uint32 { return sharedMaterialIDsCN }

func IsSharedSlotCN(slot uint16) bool {
	return slot >= FirstSharedMaterialSlotCN && int(slot) < FirstSharedMaterialSlotCN+len(sharedMaterialIDsCN)
}

func MatchesSharedMaterialCN(slot uint16, template uint32) bool {
	return IsSharedSlotCN(slot) && sharedMaterialIDsCN[slot-FirstSharedMaterialSlotCN] == template
}

func sharedSlotCN(template uint32) uint16 {
	for i, id := range sharedMaterialIDsCN {
		if template == id {
			return FirstSharedMaterialSlotCN + uint16(i)
		}
	}
	return 0
}

// The slot table is empty until a CN server opts this save in. Its persistent
// mapping also lets offline tools use the same routing on subsequent opens.
func (s *Store) openSharedMaterialsCN(ctx context.Context) error {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS stackable_items(character_id INTEGER NOT NULL,slot INTEGER NOT NULL,template INTEGER NOT NULL,quantity INTEGER NOT NULL,PRIMARY KEY(character_id,slot))`,
		`CREATE TABLE IF NOT EXISTS shared_material_slots_cn(template INTEGER PRIMARY KEY,slot INTEGER UNIQUE NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS account_materials_cn(account TEXT NOT NULL,template INTEGER NOT NULL,
			quantity INTEGER NOT NULL CHECK(quantity BETWEEN 0 AND 4294967295),PRIMARY KEY(account,template))`,
		`CREATE TABLE IF NOT EXISTS account_inventory_items_cn(account TEXT NOT NULL,slot INTEGER NOT NULL CHECK(slot BETWEEN 0 AND 63),
			template INTEGER NOT NULL,quantity INTEGER NOT NULL CHECK(quantity BETWEEN 0 AND 4294967295),PRIMARY KEY(account,slot))`,
		`CREATE VIEW IF NOT EXISTS carried_stacks_cn AS
			SELECT character_id,slot,template,quantity FROM stackable_items
			UNION ALL SELECT c.id,m.slot,b.template,b.quantity FROM characters c
			JOIN account_materials_cn b ON b.account=c.account
			JOIN shared_material_slots_cn m ON m.template=b.template WHERE b.quantity>0`,
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// EnableSharedMaterialsCN migrates only actual carried stacks. The source rows
// are archived, credited and removed in the same transaction. On restart only
// newly imported legacy rows can be folded in. Never scan mail or vaults.
func (s *Store) EnableSharedMaterialsCN(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The table is a pure projection of sharedMaterialIDsCN. Rebuild it in one
	// statement batch: adding a soul in the middle shifts later items to a new
	// slot, which would otherwise collide with the old UNIQUE(slot) holder
	// before its template row is updated (e.g. 10415190 -> 380 while the old
	// 10415191 row still owns 380).
	if _, err = tx.ExecContext(ctx, `DELETE FROM shared_material_slots_cn`); err != nil {
		return err
	}
	for i, template := range sharedMaterialIDsCN {
		if _, err = tx.ExecContext(ctx, `INSERT INTO shared_material_slots_cn(template,slot) VALUES(?,?)`, template, FirstSharedMaterialSlotCN+i); err != nil {
			return err
		}
	}
	// A CHECK failure (including a merged balance above uint32) aborts the
	// migration before any legacy stacks disappear.
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS material_migration_cn(account TEXT NOT NULL,character_id INTEGER NOT NULL,
			slot INTEGER NOT NULL,template INTEGER NOT NULL,quantity INTEGER NOT NULL CHECK(quantity BETWEEN 0 AND 4294967295),
			migrated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`INSERT INTO material_migration_cn(account,character_id,slot,template,quantity)
			SELECT c.account,i.character_id,i.slot,i.template,i.quantity FROM stackable_items i
			JOIN characters c ON c.id=i.character_id JOIN shared_material_slots_cn m ON m.template=i.template
			WHERE c.account NOT LIKE 'deleted:%'`,
		`INSERT INTO account_materials_cn(account,template,quantity)
			SELECT c.account,i.template,sum(i.quantity) FROM stackable_items i
			JOIN characters c ON c.id=i.character_id JOIN shared_material_slots_cn m ON m.template=i.template
			WHERE c.account NOT LIKE 'deleted:%'
			GROUP BY c.account,i.template
			ON CONFLICT(account,template) DO UPDATE SET quantity=account_materials_cn.quantity+excluded.quantity`,
		`DELETE FROM stackable_items WHERE template IN (SELECT template FROM shared_material_slots_cn)
			AND character_id IN (SELECT id FROM characters WHERE account NOT LIKE 'deleted:%')`,
	} {
		if _, err = tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("migrate CN shared materials: %w", err)
		}
	}
	if err = migrateAccountInventorySoulsCN(ctx, tx); err != nil {
		return fmt.Errorf("migrate CN account inventory: %w", err)
	}
	return tx.Commit()
}

// An older standalone GM can still grant into the bag while the server is
// running. Import those grants before restoring the account on character entry.
func (s *Store) ReconcileSharedMaterialsCN(ctx context.Context, role int64) error {
	var pending bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM characters c
		JOIN stackable_items i ON i.character_id=c.id JOIN shared_material_slots_cn m ON m.template=i.template
		WHERE c.account=(SELECT account FROM characters WHERE id=?))`, role).Scan(&pending)
	if err != nil || !pending {
		return err
	}
	return s.EnableSharedMaterialsCN(ctx)
}

func (s *Store) SharedMaterialsCN(ctx context.Context, role int64) (MaterialBalancesCN, error) {
	var out MaterialBalancesCN
	rows, err := s.db.QueryContext(ctx, `SELECT template,quantity FROM account_materials_cn
		WHERE account=(SELECT account FROM characters WHERE id=?)`, role)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var template, count uint32
		if err = rows.Scan(&template, &count); err != nil {
			return out, err
		}
		if slot := sharedSlotCN(template); slot != 0 {
			out[slot-FirstSharedMaterialSlotCN] = count
		}
	}
	return out, rows.Err()
}

// CNMaterialSlot lets a reward planner reserve the fixed position even when
// the corresponding balance is zero and therefore absent from Items.
func (s *Store) CNMaterialSlot(ctx context.Context, template uint32) (uint16, error) {
	if sharedSlotCN(template) == 0 {
		return 0, nil
	}
	var slot uint16
	err := s.db.QueryRowContext(ctx, `SELECT slot FROM shared_material_slots_cn WHERE template=?`, template).Scan(&slot)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return slot, err
}

func debitSharedDeltaCN(ctx context.Context, tx *sql.Tx, role int64, d StackableDelta) error {
	item, err := debitSharedCN(ctx, tx, role, d.Slot, d.Template, d.Before-d.After)
	if err != nil {
		return err
	}
	if item.Quantity != d.After {
		return fmt.Errorf("shared material %d changed before commit", d.Template)
	}
	return nil
}

func sharedBalanceCN(ctx context.Context, tx *sql.Tx, role int64, template uint32) (Item, bool, error) {
	slot := sharedSlotCN(template)
	if slot == 0 {
		return Item{}, false, nil
	}
	item := Item{Slot: slot, Template: template}
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(b.quantity,0) FROM shared_material_slots_cn m
		LEFT JOIN account_materials_cn b ON b.template=m.template AND b.account=(SELECT account FROM characters WHERE id=?)
		WHERE m.template=? AND m.slot=?`, role, template, slot).Scan(&item.Quantity)
	if err == sql.ErrNoRows {
		return Item{}, false, nil
	}
	return item, true, err
}

func creditSharedCN(ctx context.Context, tx *sql.Tx, role int64, template, count uint32) (Item, bool, error) {
	item, ok, err := sharedBalanceCN(ctx, tx, role, template)
	if !ok || err != nil {
		return item, ok, err
	}
	if count == 0 || count > ^uint32(0)-item.Quantity {
		return Item{}, true, fmt.Errorf("invalid shared material quantity for %d", template)
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO account_materials_cn(account,template,quantity)
		VALUES((SELECT account FROM characters WHERE id=?),?,?)
		ON CONFLICT(account,template) DO UPDATE SET quantity=account_materials_cn.quantity+excluded.quantity
		RETURNING quantity`, role, template, count).Scan(&item.Quantity)
	return item, true, err
}

// Only debit a slot/template pair that was matched by the transaction's
// material planner or an explicit skill request. Never fall back to another slot.
func debitSharedCN(ctx context.Context, tx *sql.Tx, role int64, slot uint16, template, count uint32) (Item, error) {
	if !MatchesSharedMaterialCN(slot, template) || count == 0 {
		return Item{}, ErrInsufficientStack
	}
	item := Item{Slot: slot, Template: template}
	err := tx.QueryRowContext(ctx, `UPDATE account_materials_cn SET quantity=quantity-?
		WHERE account=(SELECT account FROM characters WHERE id=?) AND template=? AND quantity>=?
		RETURNING quantity`, count, role, template, count).Scan(&item.Quantity)
	if err == sql.ErrNoRows {
		err = ErrInsufficientStack
	}
	return item, err
}

// SharedMaterialTemplateCN reports whether template is one of the 17
// account-shared materials routed to space 36 / account_materials_cn.
func SharedMaterialTemplateCN(template uint32) bool {
	return sharedSlotCN(template) != 0
}
