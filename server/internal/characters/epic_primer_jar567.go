package characters

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"dnflocal/internal/catalog"
	"encoding/json"
	"fmt"
	"math/big"
)

// Returns handled=false for unrelated C27 sources. The receipt is checked
// before the source slot so replay after consuming the last jar is safe.
func (s *Store) TryOpenEpicPrimerJar567(ctx context.Context, role int64, slot uint16, key string, allowed bool, tickets *catalog.UpgradeTicketCatalog) (Item, bool, error) {
	var out Item
	if role <= 0 || key == "" {
		return out, false, fmt.Errorf("invalid jar identity")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS event_box_receipt567(role INTEGER NOT NULL,request_key TEXT NOT NULL,payload BLOB NOT NULL,result BLOB NOT NULL,PRIMARY KEY(role,request_key))"); err != nil {
		return out, false, err
	}
	key = "epic-primer-jar:" + key
	payload, _ := json.Marshal([]uint32{uint32(slot), catalog.EpicPrimerJar567, 1})
	var prev, data []byte
	err = tx.QueryRowContext(ctx, "SELECT payload,result FROM event_box_receipt567 WHERE role=? AND request_key=?", role, key).Scan(&prev, &data)
	if err == nil {
		if !allowed || !bytes.Equal(prev, payload) {
			return out, true, fmt.Errorf("primer jar request conflict")
		}
		if err = json.Unmarshal(data, &out); err != nil {
			return out, true, err
		}
		return out, true, tx.Commit()
	} else if err != sql.ErrNoRows {
		return out, false, err
	}
	var qty uint32
	err = tx.QueryRowContext(ctx, "SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=?", role, slot, catalog.EpicPrimerJar567).Scan(&qty)
	if err == sql.ErrNoRows {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	lo, hi, _ := StackableSlotRange("[upgradable legacy]")
	if !allowed || slot < lo || slot > hi || qty < 1 {
		return out, true, fmt.Errorf("invalid primer jar state")
	}
	var level uint32
	if err = tx.QueryRowContext(ctx, "SELECT level FROM characters WHERE id=? AND account<>'' AND account NOT LIKE 'deleted:%'", role).Scan(&level); err != nil || level < 1 {
		return out, true, fmt.Errorf("invalid primer jar role")
	}
	pool, err := tickets.EpicPrimerJarPool567()
	if err != nil {
		return out, true, err
	}
	var total int64
	for _, v := range pool {
		total += int64(v.Weight)
	}
	choice, err := rand.Int(rand.Reader, big.NewInt(total))
	if err != nil {
		return out, true, err
	}
	n := choice.Int64()
	var chosen catalog.RaidReward
	for _, v := range pool {
		if n < int64(v.Weight) {
			chosen = v
			break
		}
		n -= int64(v.Weight)
	}
	if chosen.Item == 0 {
		return out, true, fmt.Errorf("invalid primer roll")
	}
	if qty == 1 {
		_, err = tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=?", role, slot, catalog.EpicPrimerJar567)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE stackable_items SET quantity=quantity-1 WHERE character_id=? AND slot=? AND template=?", role, slot, catalog.EpicPrimerJar567)
	}
	if err != nil {
		return out, true, err
	}
	used, err := usedBagSlots(ctx, tx, role)
	if err != nil {
		return out, true, err
	}
	out, err = placeEquipment(ctx, tx, role, chosen.Item, chosen.Durability, "primer-jar:"+key, used)
	if err != nil {
		return out, true, err
	}
	data, err = json.Marshal(out)
	if err != nil {
		return out, true, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO event_box_receipt567 VALUES(?,?,?,?)", role, key, payload, data); err != nil {
		return out, true, err
	}
	return out, true, tx.Commit()
}
