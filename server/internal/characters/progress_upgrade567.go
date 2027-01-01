package characters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"dnflocal/internal/catalog"
	"encoding/binary"
	"fmt"
	"sort"
	"time"
)

type ProgressGroup567 struct {
	Name                             string
	Upgrades, Materials, Substitutes map[uint32]uint32
	Gold                             uint32
	QualityMax                       uint32            `json:"quality_max"`
	QualityWeights                   map[uint32]uint32 `json:"quality_weights"`
}
type ProgressReq567 struct {
	Op             uint16
	Space          byte
	Slot           uint16
	Mode           uint32
	Payment        uint32
	TicketSlot     uint16
	Ticket, Target uint32
}
type ProgressOutcome567 struct {
	Response               []byte
	Quality, Before, After uint32
	Replayed               bool
}

func ParseProgress567(op uint16, b []byte) (ProgressReq567, error) {
	r := ProgressReq567{Op: op}
	if op == 271 {
		if len(b) != 24 {
			return r, fmt.Errorf("black fang request length")
		}
		r.TicketSlot = binary.LittleEndian.Uint16(b)
		r.Ticket = binary.LittleEndian.Uint32(b[2:])
		r.Slot = binary.LittleEndian.Uint16(b[6:])
		r.Target = binary.LittleEndian.Uint32(b[8:])
		if r.TicketSlot < 2 || r.Slot < 9 || r.TicketSlot == r.Slot || r.TicketSlot > 32767 || r.Slot > 32767 || r.Ticket == 0 || r.Target == 0 || r.Ticket == r.Target {
			return r, fmt.Errorf("invalid black fang endpoints")
		}
		return r, nil
	}
	if len(b) != 16 {
		return r, fmt.Errorf("progress upgrade length")
	}
	var space, slot uint32
	switch op {
	case 2364:
		r.Payment = binary.LittleEndian.Uint32(b)
		space = binary.LittleEndian.Uint32(b[4:])
		slot = binary.LittleEndian.Uint32(b[8:])
		r.Mode = binary.LittleEndian.Uint32(b[12:])
	case 2473:
		space = binary.LittleEndian.Uint32(b[1:])
		slot = uint32(binary.LittleEndian.Uint16(b[5:]))
		r.Mode = binary.LittleEndian.Uint32(b[7:])
		r.Payment = binary.LittleEndian.Uint32(b[11:])
	default:
		return r, fmt.Errorf("unsupported progress upgrade")
	}
	if (space != 0 && space != 3) || slot > 32767 || space == 0 && slot < 9 || r.Mode < 1 || (op == 2364 && r.Mode > 5) || (op == 2473 && r.Mode > 4) {
		return r, fmt.Errorf("progress address or mode")
	}
	r.Space = byte(space)
	r.Slot = uint16(slot)
	return r, nil
}
func (s *Store) ChangeProgress567(ctx context.Context, role int64, key string, body []byte, req ProgressReq567, group ProgressGroup567, hash string, roll uint32, useVault bool, validate func(Item, uint32) error) (ProgressOutcome567, error) {
	out := ProgressOutcome567{}
	parsed, e := ParseProgress567(req.Op, body)
	if e != nil || parsed != req || role <= 0 || key == "" || validate == nil || hash == "" {
		return out, fmt.Errorf("invalid progress identity")
	}
	reqHash := sha256.Sum256(body)
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	var saved, resp []byte
	e = tx.QueryRowContext(ctx, "SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?", role, key).Scan(&saved, &resp)
	if e == nil {
		if !bytes.Equal(saved, reqHash[:]) {
			return out, fmt.Errorf("progress replay conflict")
		}
		out.Response = resp
		out.Replayed = true
		return out, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return out, e
	}
	var it Item
	it.Space = req.Space
	it.Slot = req.Slot
	e = tx.QueryRowContext(ctx, "SELECT i.id,i.template,i.durability,g.state FROM items i LEFT JOIN item_growth g ON g.item_id=i.id AND g.character_id=i.character_id WHERE i.character_id=? AND i.space=? AND i.slot=?", role, req.Space, req.Slot).Scan(&it.ID, &it.Template, &it.Durability, &it.State)
	if e != nil {
		return out, e
	}
	if req.Op == 271 && req.Target != it.Template {
		return out, fmt.Errorf("stale black fang target")
	}
	target := group.Upgrades[it.Template]
	if target == 0 || target == it.Template {
		return out, fmt.Errorf("target absent from actual upgrade group")
	}
	if len(it.State) == 0 {
		it.State = make([]byte, 212)
		binary.LittleEndian.PutUint16(it.State, req.Slot)
		binary.LittleEndian.PutUint32(it.State[2:], it.Template)
		binary.LittleEndian.PutUint16(it.State[11:], it.Durability)
	}
	if len(it.State) != 212 || binary.LittleEndian.Uint32(it.State[2:]) != it.Template || it.State[13] != 0 || it.State[96] != 0 || it.State[109] != 0 {
		return out, fmt.Errorf("invalid locked/sealed progress target")
	}
	if e = validate(it, target); e != nil {
		return out, e
	}
	costs := map[uint32]uint32{}
	for id, q := range group.Materials {
		if id == 0 || q == 0 {
			return out, fmt.Errorf("invalid upgrade materials")
		}
		costs[id] = q
	}
	if req.Payment == 0 {
		if group.Gold > 0 {
			costs[0] = group.Gold
		}
	} else if !(req.Op == 2364 && group.Gold == 0 && group.Materials[req.Payment] > 0) {
		q := group.Substitutes[req.Payment]
		if q == 0 || q > ^uint32(0)-costs[req.Payment] {
			return out, fmt.Errorf("upgrade payment unavailable")
		}
		costs[req.Payment] += q
	}
	if req.Op == 271 {
		if costs[req.Ticket] != 0 || costs[it.Template] != 0 || costs[target] != 0 {
			return out, fmt.Errorf("invalid black fang duplicate payments")
		}
		var id, q uint32
		if e = tx.QueryRowContext(ctx, "SELECT template,quantity FROM stackable_items WHERE character_id=? AND slot=?", role, req.TicketSlot).Scan(&id, &q); e != nil || id != req.Ticket || q == 0 {
			return out, fmt.Errorf("missing or moved black fang ticket")
		}
		// If the native shared-vault migration stored per-stack raw state, keep it synchronized below.
		var res sql.Result
		if q == 1 {
			res, e = tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity=1", role, req.TicketSlot, id)
		} else {
			res, e = tx.ExecContext(ctx, "UPDATE stackable_items SET quantity=quantity-1 WHERE character_id=? AND slot=? AND template=? AND quantity=?", role, req.TicketSlot, id, q)
		}
		if e != nil {
			return out, e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return out, fmt.Errorf("black fang ticket changed")
		}
	}
	if len(costs) == 0 {
		return out, fmt.Errorf("unsupported cost-free upgrade")
	}
	out.Before = it.Template
	out.After = target
	if req.Op == 2364 && req.Mode == 2 {
		if group.QualityMax == 0 || len(group.QualityWeights) == 0 {
			return out, fmt.Errorf("missing quality weights")
		}
		if _, e = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS diregie_progress_567(character_id INTEGER PRIMARY KEY,weapon_instance INTEGER NOT NULL,quality INTEGER NOT NULL,rules_hash TEXT NOT NULL)"); e != nil {
			return out, e
		}
		var current uint32
		var instance int64
		var oldHash string
		e = tx.QueryRowContext(ctx, "SELECT weapon_instance,quality,rules_hash FROM diregie_progress_567 WHERE character_id=?", role).Scan(&instance, &current, &oldHash)
		if e != nil && e != sql.ErrNoRows {
			return out, e
		}
		if e == nil && oldHash != hash {
			return out, fmt.Errorf("progress rules changed")
		}
		if instance != 0 && instance != it.ID {
			if current >= group.QualityMax {
				current = 0
			} else {
				return out, fmt.Errorf("other weapon has unfinished progress")
			}
		}
		if current >= group.QualityMax {
			return out, fmt.Errorf("weapon already purified")
		}
		keys := make([]uint32, 0, len(group.QualityWeights))
		var total uint64
		for inc, w := range group.QualityWeights {
			if inc == 0 || w == 0 {
				return out, fmt.Errorf("quality weight")
			}
			keys = append(keys, inc)
			total += uint64(w)
		}
		if uint64(roll) >= total {
			return out, fmt.Errorf("quality roll outside authored weights")
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		var increment uint32
		for _, inc := range keys {
			w := group.QualityWeights[inc]
			if roll < w {
				increment = inc
				break
			}
			roll -= w
		}
		out.Quality = min(group.QualityMax, current+increment)
		if out.Quality < group.QualityMax {
			out.After = it.Template
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO diregie_progress_567 VALUES(?,?,?,?) ON CONFLICT(character_id) DO UPDATE SET weapon_instance=excluded.weapon_instance,quality=excluded.quality,rules_hash=excluded.rules_hash", role, it.ID, out.Quality, hash); e != nil {
			return out, e
		}
	}
	// Only exact PVF upgrade transitions can consume a completed awakening.
	// Do not change awakening while accumulating purification quality.
	if req.Op != 271 && out.After != it.Template && it.State[197] != 0 {
		awaken, err := catalog.LoadEquipmentAwaken567()
		if err != nil {
			return out, err
		}
		next, err := awaken.ProgressAwakening567(it.Template, out.After, it.State[197])
		if err != nil {
			return out, err
		}
		it.State[197] = next
	}
	// The native 17 account material currencies are already moved out of bags
	// by RestoreSharedMaterials. Debit the authenticated account ledger in this
	// same transaction; all other currency and bag/vault rules remain unchanged.
	for id, q := range costs {
		if id == 0 {
			continue
		}
		if _, active, err := sharedMaterialDelta(ctx, tx, role, id, -int64(q)); err != nil {
			return out, err
		} else if active {
			delete(costs, id)
		}
	}
	if e = spendUpgradeCosts567(ctx, tx, role, costs, useVault); e != nil {
		return out, e
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if out.After != it.Template {
		binary.LittleEndian.PutUint32(it.State[2:], out.After)
		res, e := tx.ExecContext(ctx, "UPDATE items SET template=? WHERE id=? AND character_id=? AND space=? AND slot=? AND template=?", out.After, it.ID, role, req.Space, req.Slot, it.Template)
		if e != nil {
			return out, e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return out, fmt.Errorf("upgrade target changed")
		}
	}
	res, e := tx.ExecContext(ctx, "INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?) ON CONFLICT(item_id) DO UPDATE SET state=excluded.state,updated_at=excluded.updated_at WHERE item_growth.character_id=excluded.character_id", it.ID, role, it.State, now)
	if e != nil {
		return out, e
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return out, fmt.Errorf("upgrade state changed")
	}
	out.Response = make([]byte, 16)
	if req.Op == 2364 || req.Op == 271 {
		out.Response = out.Response[:8]
	}
	out.Response[0] = 1
	if _, e = tx.ExecContext(ctx, "INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at) VALUES(?,?,?,?,?)", role, key, reqHash[:], out.Response, now); e != nil {
		return ProgressOutcome567{}, e
	}
	if e = tx.Commit(); e != nil {
		return ProgressOutcome567{}, e
	}
	return out, nil
}
