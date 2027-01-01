package characters

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
)

const ParadoxHuntDailyQuota = 3

var ErrParadoxHuntQuota = errors.New("paradox hunt quota exhausted")

type ParadoxHuntResult struct {
	Count       int
	FatigueUsed uint16
	Replayed    bool
}

// HuntParadoxOnce applies C2399. A retry receives the current balances even
// when the original request used the final quota or the final fatigue points.
func (s *Store) HuntParadoxOnce(ctx context.Context, role int64, operation string, request []byte, now time.Time) (ParadoxHuntResult, error) {
	var out ParadoxHuntResult
	if role <= 0 || operation == "" || len(request) == 0 {
		return out, fmt.Errorf("invalid paradox hunt request")
	}
	if err := s.RefreshDailyFatigue(ctx, now); err != nil {
		return out, err
	}
	if _, err := s.ParadoxState(ctx, role, now); err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	day := ParadoxDayKey(now)
	_, replayed, err := reserveRewardRequest(ctx, tx, role, "paradox-hunt:"+operation, request, 0)
	if err != nil {
		return out, err
	}
	if replayed {
		out.Replayed = true
		err = tx.QueryRowContext(ctx, `SELECT p.hunt_count,c.fatigue_used FROM paradox_state p JOIN characters c ON c.id=p.character_id WHERE p.character_id=?`, role).Scan(&out.Count, &out.FatigueUsed)
		return out, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE paradox_state SET hunt_count=hunt_count+1
        WHERE character_id=? AND hunt_day=? AND hunt_count<? RETURNING hunt_count`, role, day, ParadoxHuntDailyQuota).Scan(&out.Count)
	if err == sql.ErrNoRows {
		return out, ErrParadoxHuntQuota
	}
	if err != nil {
		return out, err
	}

	// fatigue_events uses a database-wide primary key. The role is mandatory.
	key := fmt.Sprintf("paradox-hunt:%d:%s:%d", role, day, out.Count)
	used, _, charged, err := s.spendFatigueTx(ctx, tx, role, key, uint16(catalog.ParadoxHuntFatigue))
	if err != nil {
		return out, err
	}
	if !charged {
		return out, fmt.Errorf("conflicting paradox fatigue receipt")
	}
	reward := DisjointGrant{Template: catalog.ParadoxHuntItem, Count: 1, Kind: "[booster]"}
	if _, err = placeDisjointRewards(ctx, tx, role, []DisjointGrant{reward}); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return ParadoxHuntResult{}, err
	}
	out.FatigueUsed = used
	return out, nil
}
