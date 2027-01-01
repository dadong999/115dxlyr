package characters

import (
	"context"
	"database/sql"
	"fmt"

	"dnflocal/internal/catalog"
)

const historyFontSchema567 = `
CREATE TABLE IF NOT EXISTS history_fonts_567(
	account TEXT NOT NULL, role INTEGER NOT NULL, skin INTEGER NOT NULL,
	template INTEGER NOT NULL, PRIMARY KEY(account,role,skin));
CREATE TABLE IF NOT EXISTS history_font_selections_567(
	account TEXT NOT NULL, role INTEGER NOT NULL, category INTEGER NOT NULL CHECK(category IN (2,6)),
	skin INTEGER NOT NULL, PRIMARY KEY(account,role,category));`

type FontState567 struct {
	Owned              []uint32
	Normal, Cumulative uint32
}

func readFonts567(ctx context.Context, tx *sql.Tx, role int64) (FontState567, error) {
	var empty FontState567
	account, err := accountForCera(ctx, tx, role)
	if err != nil {
		return empty, err
	}
	state := FontState567{Normal: catalog.NormalFont567, Cumulative: catalog.CumulativeFont567}
	rows, err := tx.QueryContext(ctx, `SELECT skin FROM history_fonts_567
		WHERE account=? AND role=? ORDER BY skin`, account, role)
	if err != nil {
		return empty, err
	}
	defer rows.Close()
	for rows.Next() {
		var skin uint32
		if err = rows.Scan(&skin); err != nil {
			return empty, err
		}
		state.Owned = append(state.Owned, skin)
	}
	if err = rows.Err(); err != nil {
		return empty, err
	}
	err = tx.QueryRowContext(ctx, `SELECT coalesce(max(CASE WHEN category=2 THEN skin END),?),
		coalesce(max(CASE WHEN category=6 THEN skin END),?)
		FROM history_font_selections_567 WHERE account=? AND role=?`,
		state.Normal, state.Cumulative, account, role).Scan(&state.Normal, &state.Cumulative)
	return state, err
}

// Login only reads existing ownership. First registration creates the tables.
func (s *Store) HistoryFonts567(ctx context.Context, role int64) (FontState567, error) {
	var empty FontState567
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='history_fonts_567')").Scan(&exists); err != nil || !exists {
		return empty, err
	}
	return readFonts567(ctx, tx, role)
}

// RegisterFont567 resolves the item from the actual bag slot. Unlock and
// consumption commit together, and repeat clicks never spend a second copy.
func (s *Store) RegisterFont567(ctx context.Context, role int64, slot uint16, fonts map[uint32]catalog.HistoryFont567, raid bool) (FontState567, Item, bool, error) {
	var empty FontState567
	var item Item
	if !compatibleBagSlot(catalog.Item{Kind: "[waste]", Stackable: true}, slot) {
		return empty, item, false, fmt.Errorf("invalid damage font slot")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, item, false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, historyFontSchema567); err != nil {
		return empty, item, false, err
	}
	var account string
	var level uint32
	item.Slot = slot
	err = tx.QueryRowContext(ctx, `SELECT c.account,c.level,i.template,i.quantity
		FROM characters c JOIN stackable_items i ON c.id=i.character_id
		WHERE c.id=? AND c.account<>'' AND c.account NOT LIKE 'deleted:%' AND i.slot=? AND i.quantity>0`,
		role, slot).Scan(&account, &level, &item.Template, &item.Quantity)
	if err != nil {
		return empty, item, false, err
	}
	f, ok := fonts[item.Template]
	if !ok || level < 1 || raid && f.ExcludeRaid || f.SkinID == 0 || f.SkinID == catalog.NormalFont567 || f.SkinID == catalog.CumulativeFont567 {
		return empty, item, false, fmt.Errorf("unavailable damage font item")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO history_fonts_567(account,role,skin,template)
		VALUES(?,?,?,?) ON CONFLICT(account,role,skin) DO NOTHING`, account, role, f.SkinID, item.Template)
	if err != nil {
		return empty, item, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return empty, item, false, err
	}
	if n == 1 {
		item, err = consumeMedicine(ctx, tx, role, slot, item.Template)
		if err != nil {
			return empty, item, false, err
		}
	}
	state, err := readFonts567(ctx, tx, role)
	if err != nil {
		return empty, item, false, err
	}
	if err = tx.Commit(); err != nil {
		return empty, item, false, err
	}
	return state, item, n == 1, nil
}

func (s *Store) SelectFont567(ctx context.Context, role int64, category, skin uint32) error {
	if category != 2 && category != 6 || skin == 0 {
		return fmt.Errorf("invalid damage font selection")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, historyFontSchema567); err != nil {
		return err
	}
	account, err := accountForCera(ctx, tx, role)
	if err != nil {
		return err
	}
	defaultSkin := catalog.NormalFont567
	if category == 6 {
		defaultSkin = catalog.CumulativeFont567
	}
	if skin != defaultSkin {
		var owned bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM history_fonts_567 WHERE account=? AND role=? AND skin=?)`, account, role, skin).Scan(&owned); err != nil {
			return err
		}
		if !owned {
			return fmt.Errorf("damage font not owned")
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO history_font_selections_567(account,role,category,skin)
		VALUES(?,?,?,?) ON CONFLICT(account,role,category) DO UPDATE SET skin=excluded.skin`, account, role, category, skin)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// StackableTemplateAt resolves the stackable template in a carried slot.
func (s *Store) StackableTemplateAt(ctx context.Context, role int64, slot uint16) (uint32, error) {
	var template uint32
	if err := s.db.QueryRowContext(ctx, `SELECT template FROM stackable_items WHERE character_id=? AND slot=? AND quantity>0`, role, slot).Scan(&template); err != nil {
		return 0, fmt.Errorf("missing damage font item")
	}
	return template, nil
}
