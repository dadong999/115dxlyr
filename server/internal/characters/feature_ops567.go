package characters

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"dnflocal/internal/catalog"
)

// ---------------------------------------------------------------------------
// Shared helpers for the CN 56.7.15 avatar/emblem/inheritance operations.
// ---------------------------------------------------------------------------

func replayLookup567(ctx context.Context, tx *sql.Tx, role int64, key string, hash [32]byte) ([]byte, bool, error) {
	var saved, raw []byte
	err := tx.QueryRowContext(ctx, `SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?`, role, key).Scan(&saved, &raw)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if len(saved) != 32 || string(saved) != string(hash[:]) {
		return nil, false, fmt.Errorf("conflicting replay for %s", key)
	}
	return raw, true, nil
}

func replayClaim567(ctx context.Context, tx *sql.Tx, role int64, key string, hash [32]byte) (bool, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at)
		VALUES(?,?,?,x'',?) ON CONFLICT(character_id,operation_key) DO NOTHING`, role, key, hash[:], time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 0, nil
}

func replayStore567(ctx context.Context, tx *sql.Tx, role int64, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE item_use_replay SET response=? WHERE character_id=? AND operation_key=?`, raw, role, key)
	return err
}

func replayDecode567(raw []byte, out any) error {
	if len(raw) == 0 {
		return fmt.Errorf("empty replay payload")
	}
	return json.Unmarshal(raw, out)
}

type StackGrant567 struct {
	Template   uint32
	Count      uint32
	StackLimit uint32
}

type StackReward567 struct {
	Slot  uint16
	Item  uint32
	Count uint32
}

func effectiveStackLimit567(limit uint32) uint32 { return catalog.EffectiveStackLimit(limit) }

// grantStackRange567 places count of template in [slotMin,slotMax], merging
// into a compatible existing stack first. It returns the affected slot and the
// delta (which equals the newly inserted stack quantity when a slot is new).
func grantStackRange567(ctx context.Context, tx *sql.Tx, role int64, template, count, stackLimit uint32, slotMin, slotMax uint16, used map[uint32]bool) (StackReward567, error) {
	limit := effectiveStackLimit567(stackLimit)
	if count == 0 || uint64(count) > uint64(limit) {
		return StackReward567{}, fmt.Errorf("invalid stack grant quantity")
	}
	var slot uint16
	var qty uint32
	err := tx.QueryRowContext(ctx, `SELECT slot,quantity FROM stackable_items WHERE character_id=? AND template=? AND slot BETWEEN ? AND ? AND quantity+?<=? ORDER BY slot LIMIT 1`,
		role, template, slotMin, slotMax, count, limit).Scan(&slot, &qty)
	if err == nil {
		if _, err = tx.ExecContext(ctx, `UPDATE stackable_items SET quantity=quantity+? WHERE character_id=? AND slot=? AND template=?`, count, role, slot, template); err != nil {
			return StackReward567{}, err
		}
		return StackReward567{Slot: slot, Item: template, Count: count}, nil
	}
	if err != sql.ErrNoRows {
		return StackReward567{}, err
	}
	chosen := int(slotMin)
	for ; chosen <= int(slotMax); chosen++ {
		if used[uint32(chosen)] {
			continue
		}
		var exists int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM stackable_items WHERE character_id=? AND slot=?`, role, chosen).Scan(&exists); err != nil {
			return StackReward567{}, err
		}
		if exists == 0 {
			break
		}
	}
	if chosen > int(slotMax) {
		return StackReward567{}, fmt.Errorf("emblem compartment full")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(?,?,?,?)`, role, chosen, template, count); err != nil {
		return StackReward567{}, err
	}
	if used != nil {
		used[uint32(chosen)] = true
	}
	return StackReward567{Slot: uint16(chosen), Item: template, Count: count}, nil
}

func consumeStackSlot567(ctx context.Context, tx *sql.Tx, role int64, slot uint16, template, count uint32) error {
	if template == 0 || count == 0 {
		return fmt.Errorf("invalid stack consumption")
	}
	var qty uint32
	err := tx.QueryRowContext(ctx, `SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity>0`, role, slot, template).Scan(&qty)
	if err != nil {
		return fmt.Errorf("owned stack unavailable at slot %d", slot)
	}
	if qty < count {
		return fmt.Errorf("insufficient stack at slot %d", slot)
	}
	if qty == count {
		res, err := tx.ExecContext(ctx, `DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity=?`, role, slot, template, qty)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return fmt.Errorf("stack changed before commit")
		}
		return nil
	}
	res, err := tx.ExecContext(ctx, `UPDATE stackable_items SET quantity=quantity-? WHERE character_id=? AND slot=? AND template=? AND quantity=?`, count, role, slot, template, qty)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("stack changed before commit")
	}
	return nil
}

func consumeStackAnywhere567(ctx context.Context, tx *sql.Tx, role int64, template, count uint32) error {
	if template == 0 || count == 0 {
		return fmt.Errorf("invalid stack consumption")
	}
	remaining := count
	rows, err := tx.QueryContext(ctx, `SELECT slot,quantity FROM stackable_items WHERE character_id=? AND template=? AND quantity>0 ORDER BY slot`, role, template)
	if err != nil {
		return err
	}
	type row struct {
		slot uint16
		qty  uint32
	}
	var stacks []row
	for rows.Next() {
		var r row
		if err = rows.Scan(&r.slot, &r.qty); err != nil {
			rows.Close()
			return err
		}
		stacks = append(stacks, r)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	var total uint64
	for _, s := range stacks {
		total += uint64(s.qty)
	}
	if total < uint64(remaining) {
		return fmt.Errorf("insufficient material %d", template)
	}
	for _, s := range stacks {
		if remaining == 0 {
			break
		}
		take := s.qty
		if take > remaining {
			take = remaining
		}
		if take == s.qty {
			if _, err = tx.ExecContext(ctx, `DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity=?`, role, s.slot, template, s.qty); err != nil {
				return err
			}
		} else {
			if _, err = tx.ExecContext(ctx, `UPDATE stackable_items SET quantity=quantity-? WHERE character_id=? AND slot=? AND template=? AND quantity=?`, take, role, s.slot, template, s.qty); err != nil {
				return err
			}
		}
		remaining -= take
	}
	return nil
}

func itemState567(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, role, itemID int64) ([]byte, error) {
	var state []byte
	err := q.QueryRowContext(ctx, `SELECT state FROM item_growth WHERE item_id=? AND character_id=?`, itemID, role).Scan(&state)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("missing item state")
	}
	return state, err
}

func checkAvatarUnreferenced567(ctx context.Context, tx *sql.Tx, role, itemID int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM avatar_looks a JOIN items i ON i.id=a.clone_id AND i.character_id=? WHERE a.clone_id=? OR a.look_id=?`, role, itemID, itemID).Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return fmt.Errorf("avatar is supplying an equipped appearance")
	}
	return nil
}

func deleteItemRow567(ctx context.Context, tx *sql.Tx, role, itemID int64, space byte, slot uint16, template uint32) error {
	res, err := tx.ExecContext(ctx, `DELETE FROM items WHERE id=? AND character_id=? AND space=? AND slot=? AND template=?`, itemID, role, space, slot, template)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("item changed before commit")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM item_growth WHERE item_id=? AND character_id=?`, itemID, role); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM item_random_options WHERE item_id=?`, itemID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM item_creature WHERE item_id=?`, itemID); err != nil {
		return err
	}
	return nil
}

// ---------------------------------------------------------------------------
// C202 avatar disjoint
// ---------------------------------------------------------------------------

type AvatarDisjointSource567 struct {
	ID       int64
	Slot     uint16
	Template uint32
}

type AvatarDisjointResult567 struct {
	Rewards []StackReward567
}

func (s *Store) AvatarDisjoint567(ctx context.Context, role int64, key string, request []byte, source AvatarDisjointSource567, grants []StackGrant567) (AvatarDisjointResult567, bool, error) {
	var out AvatarDisjointResult567
	if s == nil || role <= 0 || key == "" || len(request) == 0 || len(grants) == 0 {
		return out, false, fmt.Errorf("invalid avatar disjoint request")
	}
	hash := sha256.Sum256(request)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback()
	if raw, replay, err := replayLookup567(ctx, tx, role, key, hash); err != nil {
		return out, false, err
	} else if replay {
		if err = replayDecode567(raw, &out); err != nil {
			return out, false, err
		}
		return out, true, nil
	}
	if replay, err := replayClaim567(ctx, tx, role, key, hash); err != nil || replay {
		if err != nil {
			return out, false, err
		}
		return out, false, fmt.Errorf("conflicting avatar disjoint replay")
	}
	var template uint32
	if err = tx.QueryRowContext(ctx, `SELECT template FROM items WHERE id=? AND character_id=? AND space=1 AND slot=?`, source.ID, role, source.Slot).Scan(&template); err != nil || template != source.Template {
		return out, false, fmt.Errorf("missing, changed avatar instance")
	}
	state, err := itemState567(ctx, tx, role, source.ID)
	if err != nil || len(state) != 212 || binary.LittleEndian.Uint32(state[2:]) != template {
		return out, false, fmt.Errorf("invalid avatar state")
	}
	if err = checkAvatarUnreferenced567(ctx, tx, role, source.ID); err != nil {
		return out, false, err
	}
	if err = deleteItemRow567(ctx, tx, role, source.ID, 1, source.Slot, template); err != nil {
		return out, false, err
	}
	used, err := usedBagSlots(ctx, tx, role)
	if err != nil {
		return out, false, err
	}
	for _, g := range grants {
		reward, err := grantStackRange567(ctx, tx, role, g.Template, g.Count, g.StackLimit, 289, 360, used)
		if err != nil {
			return out, false, err
		}
		out.Rewards = append(out.Rewards, reward)
	}
	if err = replayStore567(ctx, tx, role, key, out); err != nil {
		return out, false, err
	}
	if err = tx.Commit(); err != nil {
		return out, false, err
	}
	return out, false, nil
}

// ---------------------------------------------------------------------------
// C795 avatar recast
// ---------------------------------------------------------------------------

type AvatarRecastSource567 struct {
	ID       int64
	Slot     uint16
	Template uint32
	State    []byte
}

type AvatarRecastResult567 struct {
	Slot     uint16
	Item     uint32
	Instance uint32
	Option   uint16
}

func (s *Store) AvatarRecast567(ctx context.Context, role int64, key string, request []byte, sources []AvatarRecastSource567, target uint32, option byte, goldCost uint32) (AvatarRecastResult567, bool, error) {
	var out AvatarRecastResult567
	if s == nil || role <= 0 || key == "" || len(request) == 0 || len(sources) == 0 || target == 0 {
		return out, false, fmt.Errorf("invalid avatar recast request")
	}
	hash := sha256.Sum256(request)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback()
	if raw, replay, err := replayLookup567(ctx, tx, role, key, hash); err != nil {
		return out, false, err
	} else if replay {
		if err = replayDecode567(raw, &out); err != nil {
			return out, false, err
		}
		return out, true, nil
	}
	if replay, err := replayClaim567(ctx, tx, role, key, hash); err != nil || replay {
		if err != nil {
			return out, false, err
		}
		return out, false, fmt.Errorf("conflicting avatar recast replay")
	}
	for _, src := range sources {
		var template uint32
		if err = tx.QueryRowContext(ctx, `SELECT template FROM items WHERE id=? AND character_id=? AND space=1 AND slot=?`, src.ID, role, src.Slot).Scan(&template); err != nil || template != src.Template {
			return out, false, fmt.Errorf("missing, changed avatar recast source")
		}
		state, serr := itemState567(ctx, tx, role, src.ID)
		if serr != nil || len(state) != 212 || binary.LittleEndian.Uint32(state[2:]) != template || len(src.State) != 212 || string(state) != string(src.State) {
			return out, false, fmt.Errorf("avatar recast source state changed")
		}
		if err = checkAvatarUnreferenced567(ctx, tx, role, src.ID); err != nil {
			return out, false, err
		}
	}
	if goldCost > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE wallets SET gold=gold-? WHERE character_id=? AND gold>=?`, goldCost, role, goldCost)
		if err != nil {
			return out, false, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return out, false, fmt.Errorf("insufficient gold for rare avatar recast")
		}
	}
	for _, src := range sources {
		if err = deleteItemRow567(ctx, tx, role, src.ID, 1, src.Slot, src.Template); err != nil {
			return out, false, err
		}
	}
	var usedSlot int = -1
	rows, err := tx.QueryContext(ctx, `SELECT slot FROM items WHERE character_id=? AND space=1`, role)
	if err != nil {
		return out, false, err
	}
	occupied := map[int]bool{}
	for rows.Next() {
		var slot int
		if err = rows.Scan(&slot); err != nil {
			rows.Close()
			return out, false, err
		}
		occupied[slot] = true
	}
	if err = rows.Close(); err != nil {
		return out, false, err
	}
	for slot := 0; slot < 640; slot++ {
		if !occupied[slot] {
			usedSlot = slot
			break
		}
	}
	if usedSlot < 0 {
		return out, false, fmt.Errorf("full avatar bag")
	}
	origin := fmt.Sprintf("avatar-recast:%d:%x", role, hash[:8])
	res, err := tx.ExecContext(ctx, `INSERT INTO items(character_id,space,slot,template,durability,origin) VALUES(?,1,?,?,0,?)`, role, usedSlot, target, origin)
	if err != nil {
		return out, false, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return out, false, err
	}
	var state [212]byte
	binary.LittleEndian.PutUint16(state[0:], uint16(usedSlot))
	binary.LittleEndian.PutUint32(state[2:], target)
	binary.LittleEndian.PutUint16(state[11:], uint16(option))
	if _, err = tx.ExecContext(ctx, `INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?)`,
		id, role, state[:], time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return out, false, err
	}
	out = AvatarRecastResult567{Slot: uint16(usedSlot), Item: target, Instance: uint32(id), Option: uint16(option)}
	if err = replayStore567(ctx, tx, role, key, out); err != nil {
		return out, false, err
	}
	if err = tx.Commit(); err != nil {
		return out, false, err
	}
	return out, false, nil
}

// ---------------------------------------------------------------------------
// C1722 equipment inheritance
// ---------------------------------------------------------------------------

type InheritReplacement567 struct {
	ItemID   int64
	Space    byte
	Slot     uint16
	Template uint32
	OldState []byte
	NewState []byte
}

type MaterialCost567 struct {
	Template uint32
	Count    uint32
}

type InheritResult567 struct {
	Rows []InheritResultRow567
}

type InheritResultRow567 struct {
	Index    int
	Space    byte
	Slot     int16
	Template uint32
}

func (s *Store) EquipmentInherit567(ctx context.Context, role int64, key string, request []byte, replacements []InheritReplacement567, goldCost uint32, materials []MaterialCost567, result InheritResult567) (InheritResult567, bool, error) {
	var out InheritResult567
	if s == nil || role <= 0 || key == "" || len(request) == 0 || len(replacements) == 0 {
		return out, false, fmt.Errorf("invalid inheritance request")
	}
	hash := sha256.Sum256(request)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback()
	if raw, replay, err := replayLookup567(ctx, tx, role, key, hash); err != nil {
		return out, false, err
	} else if replay {
		if err = replayDecode567(raw, &out); err != nil {
			return out, false, err
		}
		return out, true, nil
	}
	if replay, err := replayClaim567(ctx, tx, role, key, hash); err != nil || replay {
		if err != nil {
			return out, false, err
		}
		return out, false, fmt.Errorf("conflicting inheritance replay")
	}
	for _, r := range replacements {
		var template uint32
		if err = tx.QueryRowContext(ctx, `SELECT template FROM items WHERE id=? AND character_id=? AND space=? AND slot=?`, r.ItemID, role, r.Space, r.Slot).Scan(&template); err != nil || template != r.Template {
			return out, false, fmt.Errorf("inheritance equipment changed")
		}
		state, serr := itemState567(ctx, tx, role, r.ItemID)
		if serr != nil || len(state) != 212 || len(r.OldState) != 212 || string(state) != string(r.OldState) {
			return out, false, fmt.Errorf("inheritance equipment state changed")
		}
		if len(r.NewState) != 212 {
			return out, false, fmt.Errorf("invalid inheritance replacement state")
		}
		res, err := tx.ExecContext(ctx, `UPDATE item_growth SET state=?,updated_at=? WHERE item_id=? AND character_id=?`,
			r.NewState, time.Now().UTC().Format(time.RFC3339Nano), r.ItemID, role)
		if err != nil {
			return out, false, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return out, false, fmt.Errorf("inheritance state changed")
		}
	}
	if goldCost > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE wallets SET gold=gold-? WHERE character_id=? AND gold>=?`, goldCost, role, goldCost)
		if err != nil {
			return out, false, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return out, false, fmt.Errorf("insufficient gold for inheritance")
		}
	}
	for _, m := range materials {
		if err = consumeStackAnywhere567(ctx, tx, role, m.Template, m.Count); err != nil {
			return out, false, err
		}
	}
	out = result
	if err = replayStore567(ctx, tx, role, key, out); err != nil {
		return out, false, err
	}
	if err = tx.Commit(); err != nil {
		return out, false, err
	}
	return out, false, nil
}

// ---------------------------------------------------------------------------
// C2408 emblem disjoint
// ---------------------------------------------------------------------------

type EmblemReward567 struct {
	Item  uint32
	Count uint32
}

type EmblemDisjointResult567 struct {
	Rewards  []EmblemReward567
	Rewarded []StackReward567
}

func (s *Store) EmblemDisjoint567(ctx context.Context, role int64, key string, request []byte, sources []EmblemDisjointSource567, rewards []EmblemReward567, grants []StackGrant567) (EmblemDisjointResult567, bool, error) {
	var out EmblemDisjointResult567
	if s == nil || role <= 0 || key == "" || len(request) == 0 || len(sources) == 0 || len(grants) == 0 {
		return out, false, fmt.Errorf("invalid emblem disjoint request")
	}
	hash := sha256.Sum256(request)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback()
	if raw, replay, err := replayLookup567(ctx, tx, role, key, hash); err != nil {
		return out, false, err
	} else if replay {
		if err = replayDecode567(raw, &out); err != nil {
			return out, false, err
		}
		return out, true, nil
	}
	if replay, err := replayClaim567(ctx, tx, role, key, hash); err != nil || replay {
		if err != nil {
			return out, false, err
		}
		return out, false, fmt.Errorf("conflicting emblem disjoint replay")
	}
	for _, src := range sources {
		if err = consumeStackSlot567(ctx, tx, role, uint16(src.Slot), src.Item, src.Count); err != nil {
			return out, false, err
		}
	}
	used, err := usedBagSlots(ctx, tx, role)
	if err != nil {
		return out, false, err
	}
	for _, g := range grants {
		reward, err := grantStackRange567(ctx, tx, role, g.Template, g.Count, g.StackLimit, 289, 360, used)
		if err != nil {
			return out, false, err
		}
		out.Rewarded = append(out.Rewarded, reward)
	}
	out.Rewards = rewards
	if err = replayStore567(ctx, tx, role, key, out); err != nil {
		return out, false, err
	}
	if err = tx.Commit(); err != nil {
		return out, false, err
	}
	return out, false, nil
}

type EmblemDisjointSource567 struct {
	Slot  uint32
	Item  uint32
	Count uint32
}

// ---------------------------------------------------------------------------
// C2409 emblem upgrade + progress table
// ---------------------------------------------------------------------------

func (s *Store) openEmblemProgress567(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS character_emblem_upgrade(
		character_id INTEGER NOT NULL,
		grade INTEGER NOT NULL CHECK(grade>0),
		points INTEGER NOT NULL CHECK(points BETWEEN 0 AND 100),
		PRIMARY KEY(character_id,grade))`)
	return err
}

func (s *Store) EmblemUpgradeProgress567(ctx context.Context, role int64) (map[int]int, error) {
	out := map[int]int{}
	if s == nil || role <= 0 {
		return out, fmt.Errorf("invalid emblem progress owner")
	}
	if err := s.openEmblemProgress567(ctx); err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT grade,points FROM character_emblem_upgrade WHERE character_id=?`, role)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var g, p int
		if err = rows.Scan(&g, &p); err != nil {
			return out, err
		}
		out[g] = p
	}
	return out, rows.Err()
}

type EmblemUpgradePlan567 struct {
	Mode            uint32
	FirstSlot       uint32
	FirstItem       uint32
	SecondSlot      uint32
	SecondItem      uint32
	MaterialSlot    uint32
	MaterialItem    uint32
	MaterialCount   uint32
	Upgraded        bool
	OriginalItem    uint32
	ResultItem      uint32
	ExpectPoints    int
	NextPoints      int // negative means no progress change
	Grade           int
	ResultStackItem uint32
	ResultLimit     uint32
}

type EmblemUpgradeResult567 struct {
	Upgraded bool
	Item     uint32
	Rewarded []StackReward567
}

func (s *Store) EmblemUpgrade567(ctx context.Context, role int64, key string, request []byte, plan EmblemUpgradePlan567) (EmblemUpgradeResult567, bool, error) {
	var out EmblemUpgradeResult567
	if s == nil || role <= 0 || key == "" || len(request) == 0 || plan.FirstItem == 0 || plan.MaterialItem == 0 || plan.MaterialCount == 0 {
		return out, false, fmt.Errorf("invalid emblem upgrade request")
	}
	hash := sha256.Sum256(request)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback()
	if raw, replay, err := replayLookup567(ctx, tx, role, key, hash); err != nil {
		return out, false, err
	} else if replay {
		if err = replayDecode567(raw, &out); err != nil {
			return out, false, err
		}
		return out, true, nil
	}
	if replay, err := replayClaim567(ctx, tx, role, key, hash); err != nil || replay {
		if err != nil {
			return out, false, err
		}
		return out, false, fmt.Errorf("conflicting emblem upgrade replay")
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS character_emblem_upgrade(
		character_id INTEGER NOT NULL, grade INTEGER NOT NULL CHECK(grade>0),
		points INTEGER NOT NULL CHECK(points BETWEEN 0 AND 100), PRIMARY KEY(character_id,grade))`); err != nil {
		return out, false, err
	}
	// Verify first emblem.
	var qty uint32
	if err = tx.QueryRowContext(ctx, `SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity>0`,
		role, plan.FirstSlot, plan.FirstItem).Scan(&qty); err != nil {
		return out, false, fmt.Errorf("emblem upgrade item is not owned at the requested address")
	}
	units := uint32(1)
	if plan.Mode == 1 {
		if plan.SecondSlot == plan.FirstSlot {
			if plan.SecondItem != plan.FirstItem {
				return out, false, fmt.Errorf("second emblem mismatch")
			}
			units = 2
			if qty < 2 {
				return out, false, fmt.Errorf("insufficient emblem units")
			}
		} else {
			var q2 uint32
			if err = tx.QueryRowContext(ctx, `SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity>0`,
				role, plan.SecondSlot, plan.SecondItem).Scan(&q2); err != nil || q2 < 1 {
				return out, false, fmt.Errorf("second emblem is not owned at the requested address")
			}
		}
	} else if qty < 1 {
		return out, false, fmt.Errorf("insufficient emblem units")
	}
	// Verify progress snapshot.
	var points int
	err = tx.QueryRowContext(ctx, `SELECT points FROM character_emblem_upgrade WHERE character_id=? AND grade=?`, role, plan.Grade).Scan(&points)
	if err == sql.ErrNoRows {
		points = 0
		err = nil
	}
	if err != nil {
		return out, false, err
	}
	if points != plan.ExpectPoints {
		return out, false, fmt.Errorf("emblem guarantee progress changed")
	}
	// Material.
	var matQty uint32
	if err = tx.QueryRowContext(ctx, `SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity>0`,
		role, plan.MaterialSlot, plan.MaterialItem).Scan(&matQty); err != nil || matQty < plan.MaterialCount {
		return out, false, fmt.Errorf("insufficient selected emblem upgrade material")
	}
	if err = consumeStackSlot567(ctx, tx, role, uint16(plan.MaterialSlot), plan.MaterialItem, plan.MaterialCount); err != nil {
		return out, false, err
	}
	if plan.Upgraded || plan.Mode == 1 {
		if err = consumeStackSlot567(ctx, tx, role, uint16(plan.FirstSlot), plan.FirstItem, units); err != nil {
			return out, false, err
		}
		if plan.Mode == 1 && plan.SecondSlot != plan.FirstSlot {
			if err = consumeStackSlot567(ctx, tx, role, uint16(plan.SecondSlot), plan.SecondItem, 1); err != nil {
				return out, false, err
			}
		}
	}
	out = EmblemUpgradeResult567{Upgraded: plan.Upgraded, Item: plan.ResultItem}
	if plan.Upgraded {
		used, err := usedBagSlots(ctx, tx, role)
		if err != nil {
			return out, false, err
		}
		reward, err := grantStackRange567(ctx, tx, role, plan.ResultStackItem, 1, plan.ResultLimit, 289, 360, used)
		if err != nil {
			return out, false, err
		}
		out.Rewarded = append(out.Rewarded, reward)
	}
	if plan.Mode == 0 {
		if _, err = tx.ExecContext(ctx, `INSERT INTO character_emblem_upgrade(character_id,grade,points) VALUES(?,?,?)
			ON CONFLICT(character_id,grade) DO UPDATE SET points=excluded.points`, role, plan.Grade, plan.NextPoints); err != nil {
			return out, false, err
		}
	}
	if err = replayStore567(ctx, tx, role, key, out); err != nil {
		return out, false, err
	}
	if err = tx.Commit(); err != nil {
		return out, false, err
	}
	return out, false, nil
}

// ---------------------------------------------------------------------------
// C2410/C2411 symbol emblem resonance state
// ---------------------------------------------------------------------------

type SymbolResonanceState567 struct {
	Exists    bool
	Revision  int64
	RulesHash string
	Symbols   []byte
	Board     []byte
}

func (s *Store) openSymbolResonance567(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS character_emblem_resonance(
		character_id INTEGER PRIMARY KEY,
		revision INTEGER NOT NULL,
		rules_hash TEXT NOT NULL,
		symbols BLOB NOT NULL CHECK(length(symbols)=15),
		board BLOB NOT NULL CHECK(length(board)=136))`)
	return err
}

func (s *Store) SymbolResonance567(ctx context.Context, role int64) (SymbolResonanceState567, error) {
	var out SymbolResonanceState567
	if s == nil || role <= 0 {
		return out, fmt.Errorf("invalid symbol resonance owner")
	}
	if err := s.openSymbolResonance567(ctx); err != nil {
		return out, err
	}
	err := s.db.QueryRowContext(ctx, `SELECT revision,rules_hash,symbols,board FROM character_emblem_resonance WHERE character_id=?`, role).
		Scan(&out.Revision, &out.RulesHash, &out.Symbols, &out.Board)
	if err == sql.ErrNoRows {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Exists = true
	return out, nil
}

type SymbolResonancePlan567 struct {
	Expected   SymbolResonanceState567
	Revision   int64
	RulesHash  string
	Symbols    []byte
	Board      []byte // persisted idle board
	WireBoard  []byte // settlement board returned to the client
	Materials  []MaterialStack567
	Response   []byte
	Mail       *MailAttachment // sender mail when a failure reward is queued
	SenderName string
}

type SymbolResonanceResult567 struct {
	Response   []byte
	Board      []byte
	Replayed   bool
	MailQueued bool
}

func (s *Store) CommitSymbolResonance567(ctx context.Context, role int64, key string, request []byte, plan SymbolResonancePlan567) (SymbolResonanceResult567, error) {
	var out SymbolResonanceResult567
	if s == nil || role <= 0 || key == "" || len(request) == 0 || len(plan.Symbols) != 15 || len(plan.Board) != 136 || len(plan.WireBoard) != 136 {
		return out, fmt.Errorf("invalid symbol resonance commit")
	}
	hash := sha256.Sum256(request)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if raw, replay, err := replayLookup567(ctx, tx, role, key, hash); err != nil {
		return out, err
	} else if replay {
		var packed struct {
			Response []byte
			Board    []byte
		}
		// Replay payload stores the exact 152 bytes returned originally.
		if err = replayDecode567(raw, &packed); err != nil {
			return out, err
		}
		out.Response, out.Board, out.Replayed = packed.Response, packed.Board, true
		return out, nil
	}
	if replay, err := replayClaim567(ctx, tx, role, key, hash); err != nil || replay {
		if err != nil {
			return out, err
		}
		return out, fmt.Errorf("conflicting symbol resonance replay")
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS character_emblem_resonance(
		character_id INTEGER PRIMARY KEY, revision INTEGER NOT NULL, rules_hash TEXT NOT NULL,
		symbols BLOB NOT NULL CHECK(length(symbols)=15), board BLOB NOT NULL CHECK(length(board)=136))`); err != nil {
		return out, err
	}
	var curRev int64
	var curHash string
	var curSymbols, curBoard []byte
	err = tx.QueryRowContext(ctx, `SELECT revision,rules_hash,symbols,board FROM character_emblem_resonance WHERE character_id=?`, role).
		Scan(&curRev, &curHash, &curSymbols, &curBoard)
	exists := err == nil
	if err != nil && err != sql.ErrNoRows {
		return out, err
	}
	if plan.Expected.Exists != exists || exists && (plan.Expected.Revision != curRev || plan.Expected.RulesHash != curHash || string(plan.Expected.Symbols) != string(curSymbols) || string(plan.Expected.Board) != string(curBoard)) {
		return out, fmt.Errorf("symbol resonance state changed before commit")
	}
	for _, m := range plan.Materials {
		if err = consumeStackSlot567(ctx, tx, role, m.Slot, m.Template, m.Quantity); err != nil {
			return out, err
		}
	}
	if exists {
		res, err := tx.ExecContext(ctx, `UPDATE character_emblem_resonance SET revision=?,rules_hash=?,symbols=?,board=? WHERE character_id=? AND revision=?`,
			plan.Revision, plan.RulesHash, plan.Symbols, plan.Board, role, curRev)
		if err != nil {
			return out, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return out, fmt.Errorf("symbol resonance state changed")
		}
	} else {
		if _, err = tx.ExecContext(ctx, `INSERT INTO character_emblem_resonance(character_id,revision,rules_hash,symbols,board) VALUES(?,?,?,?,?)`,
			role, plan.Revision, plan.RulesHash, plan.Symbols, plan.Board); err != nil {
			return out, err
		}
	}
	if plan.Mail != nil {
		rawAssets, err := json.Marshal(MailAssets{Items: []MailAttachment{*plan.Mail}})
		if err != nil {
			return out, err
		}
		sender := plan.SenderName
		if sender == "" {
			sender = "达芙妮·马弗罗"
		}
		now := time.Now().Unix()
		res, err := tx.ExecContext(ctx, `INSERT INTO mail_text_v106(sender_id,recipient_id,sender_name,body,created,state,request_key) VALUES(?,?,?,?,?,1,?)`,
			role, role, sender, "星徽共鸣奖励，请查收。", now, "symbol-resonance:"+key)
		if err != nil {
			return out, err
		}
		mailID, err := res.LastInsertId()
		if err != nil {
			return out, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO mail_assets_v109(mail_id,payload) VALUES(?,?)`, mailID, string(rawAssets)); err != nil {
			return out, err
		}
		out.MailQueued = true
	}
	out.Response = append([]byte(nil), plan.Response...)
	out.Board = append([]byte(nil), plan.WireBoard...)
	packed := struct{ Response, Board []byte }{out.Response, out.Board}
	if err = replayStore567(ctx, tx, role, key, packed); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	return out, nil
}

// consume counts used by resonance material selection.
// ResonanceMaterialPlan567 selects stacks for a resonance attempt.
func (s *Store) ResonanceMaterialPlan567(ctx context.Context, role int64, itemID uint32, requestedSlot int, required uint32) ([]MaterialStack567, error) {
	return s.resonanceMaterials567(ctx, role, itemID, requestedSlot, required)
}

func (s *Store) resonanceMaterials567(ctx context.Context, role int64, itemID uint32, requestedSlot int, required uint32) ([]MaterialStack567, error) {
	if required == 0 || itemID == 0 {
		return nil, fmt.Errorf("invalid resonance material request")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT slot,quantity FROM stackable_items WHERE character_id=? AND template=? AND quantity>0 ORDER BY slot`, role, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var stacks []MaterialStack567
	for rows.Next() {
		var st MaterialStack567
		if err = rows.Scan(&st.Slot, &st.Quantity); err != nil {
			return nil, err
		}
		st.Template = itemID
		stacks = append(stacks, st)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// Prefer the requested slot, then the others in slot order.
	sortSlice := func(less func(a, b MaterialStack567) bool) {
		for i := 1; i < len(stacks); i++ {
			for j := i; j > 0 && less(stacks[j], stacks[j-1]); j-- {
				stacks[j], stacks[j-1] = stacks[j-1], stacks[j]
			}
		}
	}
	sortSlice(func(a, b MaterialStack567) bool {
		pa, pb := a.Slot != uint16(requestedSlot), b.Slot != uint16(requestedSlot)
		if pa != pb {
			return !pa
		}
		return a.Slot < b.Slot
	})
	var total uint64
	for _, st := range stacks {
		total += uint64(st.Quantity)
	}
	if total < uint64(required) {
		return nil, fmt.Errorf("insufficient symbol emblem resonance material")
	}
	remaining := required
	var plan []MaterialStack567
	for _, st := range stacks {
		if remaining == 0 {
			break
		}
		take := st.Quantity
		if take > remaining {
			take = remaining
		}
		plan = append(plan, MaterialStack567{Slot: st.Slot, Template: itemID, Quantity: take})
		remaining -= take
	}
	return plan, nil
}

type MaterialStack567 struct {
	Slot     uint16
	Template uint32
	Quantity uint32
}

func sanitizeOrigin567(s string) string {
	s = strings.ReplaceAll(s, ":", "_")
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}
