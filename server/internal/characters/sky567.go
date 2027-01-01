package characters

import (
	"bytes"
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const skySchema567 = `CREATE TABLE IF NOT EXISTS sky_owner567(account TEXT PRIMARY KEY,source TEXT NOT NULL,state INTEGER NOT NULL,route INTEGER NOT NULL,start INTEGER NOT NULL,accel INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sky_week567(account TEXT NOT NULL,route INTEGER NOT NULL,week TEXT NOT NULL,count INTEGER NOT NULL,PRIMARY KEY(account,route,week));
CREATE TABLE IF NOT EXISTS sky_receipt567(account TEXT NOT NULL,role INTEGER NOT NULL,key TEXT NOT NULL,payload BLOB NOT NULL,result BLOB NOT NULL,PRIMARY KEY(account,role,key));`

type SkyState567 struct {
	State, Route     byte
	Start            int64
	Accel, Remaining uint32
	Weekly           [5]byte
}
type SkyResult567 struct {
	State         SkyState567
	Used, Reduced uint32
	Free          bool
	Rewards       []catalog.SkyReward567
	Replay        bool
	Mailed        bool
}

func skyWeek567(now time.Time) string {
	t := now.In(time.FixedZone("CN", 8*3600)).Add(-6 * time.Hour)
	return t.AddDate(0, 0, -((int(t.Weekday()) - int(time.Thursday) + 7) % 7)).Format("2006-01-02")
}
func skyPrepare567(ctx context.Context, tx *sql.Tx, role int64, r *catalog.SkyFeature567) (string, error) {
	a, e := accountForCera(ctx, tx, role)
	if e != nil {
		return "", e
	}
	if _, e = tx.ExecContext(ctx, skySchema567); e != nil {
		return "", e
	}
	var fp string
	e = tx.QueryRowContext(ctx, "SELECT source FROM sky_owner567 WHERE account=?", a).Scan(&fp)
	if e == nil {
		if fp != r.Rules.Source {
			return "", fmt.Errorf("sky source changed")
		}
		return a, nil
	}
	if e != sql.ErrNoRows {
		return "", e
	}
	// Actual user's source has zero rows in both legacy tables. Preserve nonempty
	// historical exploration until its exact source and old weekly key can be reconciled.
	legacy, e := legacyAccountOwner(ctx, tx, a)
	if e != nil {
		return "", e
	}
	if legacy > 0 {
		for _, tbl := range []string{"legacy_account_sky_exploration", "legacy_account_sky_exploration_weekly"} {
			var has bool
			if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name=?)", tbl).Scan(&has); e != nil {
				return "", e
			}
			if has {
				var n int
				if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM "+tbl+" WHERE account_id=?", legacy).Scan(&n); e != nil {
					return "", e
				}
				if n > 0 {
					return "", fmt.Errorf("nonempty legacy sky state requires reconciliation")
				}
			}
		}
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO sky_owner567 VALUES(?,?,0,255,0,0)", a, r.Rules.Source)
	return a, e
}
func skyRead567(ctx context.Context, tx *sql.Tx, a string, r *catalog.SkyFeature567, now time.Time) (SkyState567, error) {
	var v SkyState567
	e := tx.QueryRowContext(ctx, "SELECT state,route,start,accel FROM sky_owner567 WHERE account=?", a).Scan(&v.State, &v.Route, &v.Start, &v.Accel)
	if e != nil {
		return v, e
	}
	rows, e := tx.QueryContext(ctx, "SELECT route,count FROM sky_week567 WHERE account=? AND week=?", a, skyWeek567(now))
	if e != nil {
		return v, e
	}
	for rows.Next() {
		var idx, n byte
		if e = rows.Scan(&idx, &n); e != nil || idx >= 5 || n > r.Rules.Routes[idx].WeeklyFree {
			rows.Close()
			return v, fmt.Errorf("invalid sky weekly state")
		}
		v.Weekly[idx] = n
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return v, e
	}
	if v.State == 1 {
		v.Remaining, e = r.Rules.Remaining(v.Route, v.Start, now.Unix(), v.Accel)
		if e != nil {
			return v, e
		}
		if v.Remaining == 0 {
			v.State = 2
		}
	} else if v.State != 0 || v.Route != 255 || v.Start != 0 || v.Accel != 0 {
		return v, fmt.Errorf("invalid persisted sky state")
	}
	return v, nil
}
func (s *Store) SkyState567(ctx context.Context, role int64, r *catalog.SkyFeature567, now time.Time) (SkyState567, error) {
	var out SkyState567
	if !r.Valid() || now.Unix() <= 0 {
		return out, fmt.Errorf("sky not ready")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	a, e := skyPrepare567(ctx, tx, role, r)
	if e != nil {
		return out, e
	}
	out, e = skyRead567(ctx, tx, a, r, now)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
func (s *Store) SkyAction567(ctx context.Context, role int64, r *catalog.SkyFeature567, cmd uint16, route byte, count uint32, key string, now time.Time, fame uint32, scene, useVault bool) (SkyResult567, error) {
	var out SkyResult567
	if !r.Valid() || role <= 0 || key == "" || len(key) > 240 || now.Unix() <= 0 || now.Unix() > int64(^uint32(0)) || !scene {
		return out, fmt.Errorf("sky unavailable")
	}
	if cmd != 2425 && cmd != 2426 && cmd != 2427 {
		return out, fmt.Errorf("unknown sky request")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	a, e := skyPrepare567(ctx, tx, role, r)
	if e != nil {
		return out, e
	}
	payload, e := json.Marshal([]uint32{uint32(cmd), uint32(route), count})
	if e != nil {
		return out, e
	}
	var prior, data []byte
	e = tx.QueryRowContext(ctx, "SELECT payload,result FROM sky_receipt567 WHERE account=? AND role=? AND key=?", a, role, key).Scan(&prior, &data)
	if e == nil {
		if !bytes.Equal(prior, payload) {
			return out, fmt.Errorf("sky replay conflict")
		}
		if e = json.Unmarshal(data, &out); e != nil {
			return out, e
		}
		out.Replay = true
		return out, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return out, e
	}
	st, e := skyRead567(ctx, tx, a, r, now)
	if e != nil {
		return out, e
	}
	// Ensure a worn, server-owned fame gate for admission only; do not prevent a
	// player from claiming already earned results after changing equipment.
	switch cmd {
	case 2425:
		rr, ok := r.Rules.Routes[route]
		if !ok || st.State != 0 || count != 0 || fame < r.Rules.Fame {
			return out, fmt.Errorf("invalid sky admission")
		}
		out.Free = st.Weekly[route] < rr.WeeklyFree
		if out.Free {
			_, e = tx.ExecContext(ctx, "INSERT INTO sky_week567 VALUES(?,?,?,1) ON CONFLICT(account,route,week) DO UPDATE SET count=count+1", a, route, skyWeek567(now))
		} else {
			m := map[uint32]uint32{rr.Material.Item: rr.Material.Count}
			m[rr.Ticket.Item] += rr.Ticket.Count
			if useVault {
				if e = s.ensureVaultTables(ctx, tx); e != nil {
					return out, e
				}
			}
			e = spendUpgradeCosts567(ctx, tx, role, m, useVault)
		}
		if e != nil {
			return out, e
		}
		_, e = tx.ExecContext(ctx, "UPDATE sky_owner567 SET state=1,route=?,start=?,accel=0 WHERE account=?", route, now.Unix(), a)
	case 2426:
		if st.State != 1 || route != 255 || count == 0 {
			return out, fmt.Errorf("invalid sky acceleration")
		}
		out.Used = min(count, (st.Remaining+r.Rules.ReduceSeconds-1)/r.Rules.ReduceSeconds)
		out.Reduced = min(st.Remaining, out.Used*r.Rules.ReduceSeconds)
		q := out.Used * r.Rules.Accelerate.Count
		if useVault {
			if e = s.ensureVaultTables(ctx, tx); e != nil {
				return out, e
			}
		}
		if e = spendUpgradeCosts567(ctx, tx, role, map[uint32]uint32{r.Rules.Accelerate.Item: q}, useVault); e != nil {
			return out, e
		}
		_, e = tx.ExecContext(ctx, "UPDATE sky_owner567 SET accel=accel+? WHERE account=?", out.Used, a)
	case 2427:
		if st.State != 2 || route != 255 || count != 0 {
			return out, fmt.Errorf("sky exploration not complete")
		}
		out.Rewards, e = r.Rewards(st.Route)
		if e != nil {
			return out, e
		}
		if _, e = eventInventoryPrepare567(ctx, tx, role, true); e != nil {
			return out, e
		}
		out.Mailed, e = skyDeliver567(ctx, tx, role, r, out.Rewards, key, now)
		if e != nil {
			return out, e
		}
		_, e = tx.ExecContext(ctx, "UPDATE sky_owner567 SET state=0,route=255,start=0,accel=0 WHERE account=?", a)
	}
	if e != nil {
		return out, e
	}
	out.State, e = skyRead567(ctx, tx, a, r, now)
	if e != nil {
		return out, e
	}
	data, e = json.Marshal(out)
	if e != nil {
		return out, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO sky_receipt567 VALUES(?,?,?,?,?)", a, role, key, payload, data); e != nil {
		return out, e
	}
	return out, tx.Commit()
}
func (s *Store) SkyOpenRewardBox567(ctx context.Context, role int64, r *catalog.SkyFeature567, slot uint16, count uint32, key string, permits ...BoosterBatch567) (Item, []BoosterGranted, error) {
	var out EventBoxResult567
	if !r.Valid() || slot < 65 || slot > 120 || !batchAllowed567(10407640, count, permits) || key == "" {
		return out.Used, nil, fmt.Errorf("invalid sky box")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return out.Used, nil, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS sky_box_receipt567(role INTEGER NOT NULL,key TEXT NOT NULL,payload BLOB NOT NULL,result BLOB NOT NULL,PRIMARY KEY(role,key))"); e != nil {
		return out.Used, nil, e
	}
	payload, _ := json.Marshal([]uint32{uint32(slot), count})
	var prior, data []byte
	e = tx.QueryRowContext(ctx, "SELECT payload,result FROM sky_box_receipt567 WHERE role=? AND key=?", role, key).Scan(&prior, &data)
	if e == nil {
		if !bytes.Equal(prior, payload) {
			return out.Used, nil, fmt.Errorf("sky box replay conflict")
		}
		if e = json.Unmarshal(data, &out); e != nil {
			return out.Used, nil, e
		}
		return out.Used, out.Granted, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return out.Used, nil, e
	}
	out.Used = Item{Template: 10407640, Slot: slot}
	if e = tx.QueryRowContext(ctx, "SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=10407640", role, slot).Scan(&out.Used.Quantity); e != nil || out.Used.Quantity < count {
		return out.Used, nil, fmt.Errorf("sky box absent")
	}
	out.Used.Quantity -= count
	if out.Used.Quantity == 0 {
		_, e = tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND slot=?", role, slot)
	} else {
		_, e = tx.ExecContext(ctx, "UPDATE stackable_items SET quantity=? WHERE character_id=? AND slot=?", out.Used.Quantity, role, slot)
	}
	if e != nil {
		return out.Used, nil, e
	}
	used, e := usedBagSlots(ctx, tx, role)
	if e != nil {
		return out.Used, nil, e
	}
	it := r.Items[10362429]
	lo, hi, ok := StackableSlotRange(it.Kind)
	if !ok {
		return out.Used, nil, fmt.Errorf("sky box reward kind")
	}
	out.Granted, e = placeBoosterStacks567(ctx, tx, role, it.ID, count, it.StackLimit, lo, hi, used)
	if e != nil {
		return out.Used, nil, e
	}
	if len(permits) == 1 {
		if e = saveBoosterBatch567(ctx, tx, role, permits[0], out.Used, out.Granted); e != nil {
			return out.Used, nil, e
		}
	}
	data, e = json.Marshal(out)
	if e != nil {
		return out.Used, nil, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO sky_box_receipt567 VALUES(?,?,?,?)", role, key, payload, data); e != nil {
		return out.Used, nil, e
	}
	return out.Used, out.Granted, tx.Commit()
}
func skyDeliver567(ctx context.Context, tx *sql.Tx, role int64, r *catalog.SkyFeature567, rewards []catalog.SkyReward567, key string, now time.Time) (bool, error) {
	// The original claim always credits account materials directly; when any
	// normal inventory reward does not fit, ALL normal rewards go to mail.
	grant := func(v catalog.SkyReward567, used map[uint32]bool) error {
		it := r.Items[v.Item]
		lo, hi, ok := StackableSlotRange(it.Kind)
		if !ok {
			return fmt.Errorf("sky reward has no bag page")
		}
		_, e := placeStackable(ctx, tx, role, v.Item, v.Count, it.StackLimit, lo, hi, used)
		return e
	}
	var ordinary []catalog.SkyReward567
	for _, v := range rewards {
		if _, ok := catalog.SharedMaterialSlot(v.Item); ok || v.Item == catalog.SkyAccountReward567 {
			if e := grant(v, map[uint32]bool{}); e != nil {
				return false, e
			}
		} else {
			ordinary = append(ordinary, v)
		}
	}
	if len(ordinary) == 0 {
		return false, nil
	}
	if _, e := tx.ExecContext(ctx, "SAVEPOINT sky_bag"); e != nil {
		return false, e
	}
	used, e := usedBagSlots(ctx, tx, role)
	if e != nil {
		return false, e
	}
	full := false
	for _, v := range ordinary {
		e = grant(v, used)
		if e != nil {
			if !strings.Contains(e.Error(), "bag full") && !strings.Contains(e.Error(), "stack quantity overflow") {
				return false, e
			}
			full = true
			break
		}
	}
	if !full {
		_, e = tx.ExecContext(ctx, "RELEASE sky_bag")
		return false, e
	}
	if _, e = tx.ExecContext(ctx, "ROLLBACK TO sky_bag"); e != nil {
		return false, e
	}
	if _, e = tx.ExecContext(ctx, "RELEASE sky_bag"); e != nil {
		return false, e
	}
	var n int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM mail_text_v106 WHERE recipient_id=? AND state<>0", role).Scan(&n); e != nil {
		return false, e
	}
	if n+len(ordinary) > 255 {
		return false, fmt.Errorf("sky mailbox full; exploration remains claimable")
	}
	for i, v := range ordinary {
		it := r.Items[v.Item]
		if v.Count == 0 || v.Count > catalog.EffectiveStackLimit(it.StackLimit) {
			return false, fmt.Errorf("sky mail attachment exceeds source stack")
		}
		payload, e := json.Marshal(MailAssets{Items: []MailAttachment{{Template: v.Item, Count: v.Count, Kind: it.Kind, StackLimit: it.StackLimit}}})
		if e != nil {
			return false, e
		}
		var mailID int64
		if e = tx.QueryRowContext(ctx, "INSERT INTO mail_text_v106(sender_id,recipient_id,sender_name,body,created,state,request_key) VALUES(0,?,'绯焰之艾莉娅','冒险家， 感谢你支援本次旅程。',?,1,?) RETURNING id", role, now.Unix(), fmt.Sprintf("sky:%d:%s:%d", role, key, i)).Scan(&mailID); e != nil {
			return false, e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO mail_assets_v109(mail_id,payload) VALUES(?,?)", mailID, string(payload)); e != nil {
			return false, e
		}
	}
	return true, nil
}
