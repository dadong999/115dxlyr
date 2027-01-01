package characters

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// dnlCreditSealTx initializes the same default balance as DnlSealBalance.
// Scanning into uint32 also rejects overflow before the caller can commit.
func dnlCreditSealTx(ctx context.Context, tx *sql.Tx, role int64, delta uint32) (uint32, error) {
	var balance uint32
	err := tx.QueryRowContext(ctx, `INSERT INTO dnl_state(character_id,seal,seal_set) VALUES(?,?,1)
        ON CONFLICT(character_id) DO UPDATE SET seal=CASE WHEN seal_set=0 THEN ? ELSE seal END + ?, seal_set=1
        RETURNING seal`, role, uint64(DnlDefaultSeal)+uint64(delta), DnlDefaultSeal, delta).Scan(&balance)
	return balance, err
}

type DnlDailyClaim struct {
	Claimed, Boxed bool
	Balance        uint32
}

// ClaimDnlDailyOnce commits exactly one reward per character, period and key.
// A stale mission list must not make a claimed reward available a second time.
func (s *Store) ClaimDnlDailyOnce(ctx context.Context, role int64, period string, key byte, box DisjointGrant, fallback uint32) (DnlDailyClaim, error) {
	var out DnlDailyClaim
	if role <= 0 || period == "" || key < 20 || key > 31 || fallback == 0 {
		return out, fmt.Errorf("invalid home mission claim")
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	operation := fmt.Sprintf("dnl-daily:%s:%d", period, key)
	_, replayed, err := reserveRewardRequest(ctx, tx, role, operation, []byte{key}, 0)
	if err != nil || replayed {
		return out, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE dnl_missions SET
        s0=CASE WHEN k0=? THEN 255 ELSE s0 END,
        s1=CASE WHEN k1=? THEN 255 ELSE s1 END,
        s2=CASE WHEN k2=? THEN 255 ELSE s2 END
        WHERE character_id=? AND period=? AND ((k0=? AND s0 BETWEEN 1 AND 254)
            OR (k1=? AND s1 BETWEEN 1 AND 254) OR (k2=? AND s2 BETWEEN 1 AND 254))`,
		key, key, key, role, period, key, key, key)
	if err != nil {
		return out, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return out, err
	}
	if box.Template != 0 {
		_, err = placeDisjointRewards(ctx, tx, role, []DisjointGrant{box})
		if err != nil && !errors.Is(err, ErrDisjointBagFull) {
			return out, err
		}
		out.Boxed = err == nil
	}
	if !out.Boxed {
		out.Balance, err = dnlCreditSealTx(ctx, tx, role, fallback)
		if err != nil {
			return DnlDailyClaim{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return DnlDailyClaim{}, err
	}
	out.Claimed = true
	return out, nil
}

type DnlSale struct {
	Item, Count, Gain, Balance uint32
	Replayed                   bool
}

// SellDnlMaterialOnce binds the sale to the original C1926 request before
// reading the slot. A later retry cannot sell a replacement stack.
func (s *Store) SellDnlMaterialOnce(ctx context.Context, role int64, operation string, request []byte, price func(uint32) uint32) (DnlSale, error) {
	var out DnlSale
	if role <= 0 || operation == "" || len(request) != 12 || price == nil {
		return out, fmt.Errorf("invalid home sale")
	}
	slot, count := binary.LittleEndian.Uint32(request[4:]), binary.LittleEndian.Uint32(request[8:])
	if slot > math.MaxUint16 || IsSharedSlotCN(uint16(slot)) || count == 0 || count > 99999 {
		return out, fmt.Errorf("invalid home sale slot or count")
	}
	if err := s.dnlEnsure(ctx, role); err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	_, out.Replayed, err = reserveRewardRequest(ctx, tx, role, "dnl-sell:"+operation, request, 0)
	if err != nil {
		return out, err
	}
	if out.Replayed {
		err = tx.QueryRowContext(ctx, "SELECT seal FROM dnl_state WHERE character_id=?", role).Scan(&out.Balance)
		return out, err
	}
	var available uint32
	err = tx.QueryRowContext(ctx, `SELECT template,quantity FROM stackable_items
        WHERE character_id=? AND slot=? AND template BETWEEN 10332000 AND 10334000 AND quantity>0`, role, slot).Scan(&out.Item, &available)
	if err != nil {
		return out, err
	}
	out.Count = min(count, available)
	gain := uint64(price(out.Item)) * uint64(out.Count)
	if gain == 0 || gain > math.MaxUint32 {
		return out, fmt.Errorf("invalid home sale price")
	}
	out.Gain = uint32(gain)
	if available == out.Count {
		_, err = tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND slot=?", role, slot)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE stackable_items SET quantity=quantity-? WHERE character_id=? AND slot=?", out.Count, role, slot)
	}
	if err != nil {
		return out, err
	}
	out.Balance, err = dnlCreditSealTx(ctx, tx, role, out.Gain)
	if err != nil {
		return DnlSale{}, err
	}
	if err = tx.Commit(); err != nil {
		return DnlSale{}, err
	}
	return out, nil
}
