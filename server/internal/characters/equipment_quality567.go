package characters

import (
	"bytes"
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"encoding/binary"
	"fmt"
	"time"
)

type EquipmentQualityCommit567 struct {
	Role           int64
	Before         Item
	Box            Item
	Rule           catalog.KaleidoRule567
	Seed           uint32
	Key            string
	Hash, Response []byte
	Permanent      bool
	Now            time.Time
}

// Quality is a single source-authorized four-byte change. The owned target,
// exact prior core and bag payment are compared atomically. A persisted core
// is never regenerated, and separate random options/creature metadata are
// untouched. For a new ordinary equipment row only identity/durability seed
// state is initialized, matching the existing InventoryStateRecord defaults.
func (s *Store) CommitEquipmentQuality567(ctx context.Context, c EquipmentQualityCommit567) (EnhanceResult, error) {
	var out EnhanceResult
	le := binary.LittleEndian
	b, x := c.Before, c.Box
	if c.Role <= 0 || b.ID <= 0 || b.Template == 0 || b.Quantity != 0 || b.Creature != nil || b.Space != 0 && b.Space != 3 || b.Space == 0 && b.Slot == x.Slot || x.ID != 0 || x.Space != 0 || x.Slot < 3 || x.Quantity == 0 || x.Template == 0 || len(b.State) != 0 && len(b.State) != 212 || len(c.Hash) != 32 || c.Key == "" || len(c.Response) != 16 || c.Response[0] != 1 || le.Uint16(c.Response[1:]) != x.Slot || le.Uint32(c.Response[3:]) != x.Quantity-1 || le.Uint16(c.Response[7:]) != 1 || c.Now.IsZero() {
		return out, fmt.Errorf("invalid quality adjustment commit")
	}
	rule, e := catalog.ParseKaleido567(x.Template, c.Rule.Source)
	if e != nil || rule.ID != x.Template {
		return out, fmt.Errorf("invalid quality material rule: %v", e)
	}
	if !c.Permanent && !rule.Expires.IsZero() && !c.Now.Before(rule.Expires) {
		return out, fmt.Errorf("quality material expired")
	}
	pct := catalog.QualityPercent567(c.Seed)
	if c.Seed == 0 || pct < rule.Min || pct > rule.Max || pct == 100 && c.Seed != catalog.MaxSuperiorQualitySeed567 {
		return out, fmt.Errorf("quality seed outside source rule")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	var h, resp []byte
	e = tx.QueryRowContext(ctx, "SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?", c.Role, c.Key).Scan(&h, &resp)
	if e == nil {
		if !bytes.Equal(h, c.Hash) {
			return out, fmt.Errorf("quality replay mismatch")
		}
		return EnhanceResult{Response: resp, Replayed: true}, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return out, e
	}
	if _, e = accountForCera(ctx, tx, c.Role); e != nil {
		return out, e
	}
	var raw []byte
	var dur uint16
	e = tx.QueryRowContext(ctx, "SELECT i.durability,g.state FROM items i LEFT JOIN item_growth g ON i.id=g.item_id AND i.character_id=g.character_id WHERE i.character_id=? AND i.id=? AND i.space=? AND i.slot=? AND i.template=?", c.Role, b.ID, b.Space, b.Slot, b.Template).Scan(&dur, &raw)
	if e != nil || dur != b.Durability || !bytes.Equal(raw, b.State) {
		return out, fmt.Errorf("quality target changed: %v", e)
	}
	core := bytes.Clone(raw)
	if len(core) == 0 {
		core = make([]byte, 212)
		le.PutUint16(core, b.Slot)
		le.PutUint32(core[2:], b.Template)
		le.PutUint16(core[11:], dur)
	}
	if len(core) != 212 || le.Uint32(core[2:]) != b.Template || le.Uint16(core[11:]) != dur || core[13] != 0 || core[96] != 0 || core[109] != 0 || core[19] > 4 {
		return out, fmt.Errorf("quality target sealed or locked")
	}
	if expiry := le.Uint32(core[56:]); !c.Permanent && expiry != 0 && expiry != 0xffffffff && int64(expiry) <= c.Now.Unix() {
		return out, fmt.Errorf("quality target expired")
	}
	if rule.CooldownMS > 0 {
		key := fmt.Sprintf("item:%d", x.Template)
		if rule.CooldownGroup != 0 {
			key = fmt.Sprintf("group:%d", rule.CooldownGroup)
		}
		if _, e = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS character_item_cooldown(character_id INTEGER NOT NULL,cooldown_key TEXT NOT NULL,until_ms INTEGER NOT NULL,PRIMARY KEY(character_id,cooldown_key))"); e != nil {
			return out, e
		}
		var prior int64
		if e = tx.QueryRowContext(ctx, "SELECT coalesce(max(until_ms),0) FROM character_item_cooldown WHERE character_id=? AND cooldown_key=?", c.Role, key).Scan(&prior); e != nil {
			return out, e
		}
		has, e := skinTable567(ctx, tx, "legacy_character_item_cooldown")
		if e != nil {
			return out, e
		}
		if has {
			var legacy int64
			if e = tx.QueryRowContext(ctx, "SELECT coalesce(max(until_ms),0) FROM legacy_character_item_cooldown WHERE character_id=? AND cooldown_key=?", c.Role, key).Scan(&legacy); e != nil {
				return out, e
			}
			prior = max(prior, legacy)
		}
		if prior > c.Now.UnixMilli() {
			return out, fmt.Errorf("quality adjustment cooldown")
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO character_item_cooldown(character_id,cooldown_key,until_ms) VALUES(?,?,?) ON CONFLICT(character_id,cooldown_key) DO UPDATE SET until_ms=excluded.until_ms", c.Role, key, c.Now.UnixMilli()+int64(rule.CooldownMS)); e != nil {
			return out, e
		}
	}
	var res sql.Result
	if x.Quantity == 1 {
		res, e = tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity=?", c.Role, x.Slot, x.Template, x.Quantity)
	} else {
		res, e = tx.ExecContext(ctx, "UPDATE stackable_items SET quantity=quantity-1 WHERE character_id=? AND slot=? AND template=? AND quantity=?", c.Role, x.Slot, x.Template, x.Quantity)
	}
	if e != nil {
		return out, e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return out, fmt.Errorf("quality material stack changed")
	}
	// The item may have moved since the last growth update. Its current
	// address was verified above in the same transaction.
	le.PutUint16(core, b.Slot)
	le.PutUint32(core[6:10], c.Seed)
	now := c.Now.UTC().Format(time.RFC3339Nano)
	if _, e = tx.ExecContext(ctx, "INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?) ON CONFLICT(item_id) DO UPDATE SET state=excluded.state,updated_at=excluded.updated_at", b.ID, c.Role, core, now); e != nil {
		return out, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at) VALUES(?,?,?,?,?)", c.Role, c.Key, c.Hash, c.Response, now); e != nil {
		return out, e
	}
	return EnhanceResult{Response: bytes.Clone(c.Response)}, tx.Commit()
}
