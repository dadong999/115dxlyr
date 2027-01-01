package characters

import (
	"context"
	"fmt"
)

// DnlBeginCommission never replaces a pending or unclaimed commission, even
// when the client retries a start after reconnecting.
func (s *Store) DnlBeginCommission(ctx context.Context, role int64, npc, start, end uint32) (bool, error) {
	if role <= 0 || npc == 0 || end <= start {
		return false, fmt.Errorf("invalid DNL commission")
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO dnl_commission(character_id,npc_id,start_unix,end_unix)
        VALUES(?,?,?,?) ON CONFLICT(character_id,npc_id) DO NOTHING`, role, npc, start, end)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// DnlClaimCommission consumes only the exact period used to calculate the
// rewards. Failure to place even the last box restores the commission.
func (s *Store) DnlClaimCommission(ctx context.Context, role int64, npc, start, end, now uint32, boxes []DisjointGrant, shop []uint32) (bool, error) {
	const goodman = 400001308
	if role <= 0 || npc == 0 || start >= end || end > now || (npc != goodman && len(boxes) == 0) {
		return false, fmt.Errorf("invalid or unfinished DNL commission")
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM dnl_commission WHERE character_id=? AND npc_id=? AND start_unix=? AND end_unix=?`, role, npc, start, end)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return false, err
	}
	if npc == goodman {
		// Round 60% of the remaining growing time to the nearest second.
		_, err = tx.ExecContext(ctx, `UPDATE dnl_farm SET boosted=0,
            mature_unix=CASE WHEN seed_item_id>0 AND mature_unix>? THEN ?+max(1, ((mature_unix-?)*3+2)/5) ELSE mature_unix END
            WHERE character_id=?`, now, now, now, role)
		if err != nil {
			return false, err
		}
	} else if _, err = placeDisjointRewards(ctx, tx, role, boxes); err != nil {
		return false, err
	}
	if len(shop) > 0 {
		// First two candidates in the shuffled pool always offer a change.
		if len(shop) < 2 || shop[0] == shop[1] || !dnlValidSecretShop(shop[0]) || !dnlValidSecretShop(shop[1]) {
			return false, fmt.Errorf("invalid DNL secret shop options")
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO dnl_secret_shop(character_id,shop_id) VALUES(?,?)
            ON CONFLICT(character_id) DO UPDATE SET shop_id=CASE WHEN shop_id=excluded.shop_id THEN ? ELSE excluded.shop_id END`, role, shop[0], shop[1])
		if err != nil {
			return false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// DnlGatherOnce records the node and the material credit in one transaction.
// Only the active wave accepts claims. A full material bag leaves the node available.
func (s *Store) DnlGatherOnce(ctx context.Context, role int64, wave uint32, slot byte, item uint32) (bool, error) {
	if role <= 0 || wave == 0 || item == 0 {
		return false, fmt.Errorf("invalid DNL gather")
	}
	if err := s.openDnlGatherSchema(ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO dnl_gather_collected(character_id,wave,slot)
        SELECT ?,next_wave,? FROM dnl_gather_state WHERE id=1 AND next_wave=?
        ON CONFLICT(character_id,wave,slot) DO NOTHING`, role, slot, wave)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return false, err
	}
	if err = dnlCreditMaterialsTx(ctx, tx, []DisjointGrant{{Template: item, Count: 1}}); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
