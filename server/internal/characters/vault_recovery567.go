package characters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"dnflocal/internal/catalog"
	"encoding/binary"
	"fmt"
	"time"
)

type VaultRecoveryOutcome567 struct {
	Item     Item
	Response []byte
	Replayed bool
}

func (s *Store) UseVaultRecovery567(ctx context.Context, role int64, key string, raw []byte, rule catalog.ShopMedicine, now time.Time, use ...NightmareRecoveryUse) (VaultRecoveryOutcome567, error) {
	var out VaultRecoveryOutcome567
	if role <= 0 || key == "" || len(raw) != 16 || rule.Template == 0 || rule.Group == 0 || rule.CooldownMS == 0 || rule.RecoveryEffect != 0 || rule.TownSpeedPercent != 0 {
		return out, fmt.Errorf("invalid ordinary recovery")
	}
	slot, space, template := binary.LittleEndian.Uint16(raw), raw[2], binary.LittleEndian.Uint32(raw[7:])
	if slot > 32767 || template != rule.Template || space == 0 && slot < 3 || space != 0 && !IsVaultSpace(space) {
		return out, fmt.Errorf("invalid recovery source")
	}
	for _, v := range raw[11:] {
		if v != 0 {
			return out, fmt.Errorf("invalid recovery padding")
		}
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	var level uint32
	var account string
	if e = tx.QueryRowContext(ctx, "SELECT account,level FROM characters WHERE id=? AND account<>'' AND account NOT LIKE 'deleted:%'", role).Scan(&account, &level); e != nil || level < rule.MinimumLevel {
		return out, fmt.Errorf("invalid recovery owner/level")
	}
	digest := sha256.Sum256(raw)
	var saved, response []byte
	e = tx.QueryRowContext(ctx, "SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?", role, key).Scan(&saved, &response)
	if e == nil {
		if !bytes.Equal(saved, digest[:]) {
			return out, fmt.Errorf("recovery receipt conflict")
		}
		out.Replayed = true
		out.Response = response
		return out, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return out, e
	}
	if e = s.ensureVaultTables(ctx, tx); e != nil {
		return out, e
	}
	var row Item
	row.Space, row.Slot, row.Template = space, slot, template
	var owner int64 = role
	var directAccount bool
	if space == AccountVaultSpace && s.nativeVaultRules != nil {
		resolved, err := s.accountVaultPrepare(ctx, tx, role, s.nativeVaultRules, s.nativeVaultLookup)
		if err != nil || resolved != account {
			return out, fmt.Errorf("invalid native vault owner")
		}
		var capacity uint16
		if e = tx.QueryRowContext(ctx, "SELECT slots FROM account_vaults WHERE account=?", account).Scan(&capacity); e != nil || slot >= capacity {
			return out, fmt.Errorf("vault recovery slot outside capacity")
		}
		if e = tx.QueryRowContext(ctx, "SELECT quantity,item_id,state FROM account_vault_items WHERE account=? AND slot=? AND template=? AND quantity>0", account, slot, template).Scan(&row.Quantity, &row.ID, &row.State); e != nil || row.ID != 0 || len(row.State) != 212 {
			return out, fmt.Errorf("missing native recovery stack")
		}
		directAccount = true
	} else {
		if space != 0 {
			v, err := s.vaultAddress(ctx, tx, role, space)
			if err != nil || slot >= v.slots {
				return out, fmt.Errorf("invalid recovery vault address")
			}
			owner = v.owner
		}
		if space == 0 && !compatibleBagSlot(catalog.Item{Kind: "[waste]", Stackable: true}, slot) {
			return out, fmt.Errorf("invalid carried recovery slot")
		}
		if e = tx.QueryRowContext(ctx, "SELECT quantity FROM "+stackTable(space)+" WHERE character_id=? AND slot=? AND template=? AND quantity>0", owner, slot, template).Scan(&row.Quantity); e != nil {
			return out, fmt.Errorf("missing recovery stack")
		}
		// Migrated personal vault/bag stack raw state must follow the quantity.
		// Ordinary fresh stacks need not have an auxiliary saved record.
		var exists bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE name='account_vault_stack_state')").Scan(&exists); e != nil {
			return out, e
		}
		if exists {
			e = tx.QueryRowContext(ctx, "SELECT state FROM account_vault_stack_state WHERE character_id=? AND space=? AND slot=? AND template=?", owner, space, slot, template).Scan(&row.State)
			if e != nil && e != sql.ErrNoRows {
				return out, e
			}
		}
	}
	if row.Quantity == 0 {
		return out, ErrInsufficientStack
	}
	if len(row.State) > 0 {
		if len(row.State) != 212 || binary.LittleEndian.Uint16(row.State) != slot || binary.LittleEndian.Uint32(row.State[2:]) != template || binary.LittleEndian.Uint32(row.State[6:]) != row.Quantity {
			return out, fmt.Errorf("invalid recovery stack state")
		}
		// The native item record has an absolute instance expiry at +56. A
		// still-valid timed potion can participate in the same native group as
		// a permanent potion. Preserve its underlying deadline byte-for-byte;
		// the client decides which slot to consume based on its native order.
		// An explicit elapsed deadline must never be bypassed here. Missing
		// deadlines are accepted only for the already-imported usable script
		// (including the configured local lifetime projection).
		deadline := binary.LittleEndian.Uint32(row.State[56:60])
		if deadline != 0 && deadline != ^uint32(0) && (deadline > 0x7fffffff || int64(deadline) <= now.Unix()) {
			return out, fmt.Errorf("expired or unverified recovery deadline")
		}
		for i, v := range row.State[10:] {
			if v != 0 && (i+10 < 56 || i+10 >= 60) {
				return out, fmt.Errorf("unverified recovery stack metadata")
			}
		}
	}
	ms := now.UnixMilli()
	if _, e = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS character_item_cooldown(character_id INTEGER NOT NULL,cooldown_key TEXT NOT NULL,until_ms INTEGER NOT NULL,PRIMARY KEY(character_id,cooldown_key))"); e != nil {
		return out, e
	}
	groupKey := fmt.Sprintf("group:%d", rule.Group)
	has, e := skinTable567(ctx, tx, "legacy_character_item_cooldown")
	if e != nil {
		return out, e
	}
	if has {
		var old int64
		if e = tx.QueryRowContext(ctx, "SELECT coalesce(max(until_ms),0) FROM legacy_character_item_cooldown WHERE character_id=? AND cooldown_key=?", role, groupKey).Scan(&old); e != nil {
			return out, e
		}
		if old > ms {
			return out, ErrMedicineCooldown
		}
	}
	res, e := tx.ExecContext(ctx, "INSERT INTO character_item_cooldown(character_id,cooldown_key,until_ms) VALUES(?,?,?) ON CONFLICT(character_id,cooldown_key) DO UPDATE SET until_ms=excluded.until_ms WHERE until_ms<=?", role, groupKey, ms+int64(rule.CooldownMS), ms)
	if e != nil {
		return out, e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return out, ErrMedicineCooldown
	}
	before := row.Quantity
	row.Quantity--
	if directAccount {
		if row.Quantity == 0 {
			e = armoryUpdate(ctx, tx, "DELETE FROM account_vault_items WHERE account=? AND slot=? AND template=? AND quantity=? AND item_id=0 AND state=?", account, slot, template, before, row.State)
		} else {
			next := bytes.Clone(row.State)
			binary.LittleEndian.PutUint32(next[6:], row.Quantity)
			e = armoryUpdate(ctx, tx, "UPDATE account_vault_items SET quantity=?,state=? WHERE account=? AND slot=? AND template=? AND quantity=? AND item_id=0 AND state=?", row.Quantity, next, account, slot, template, before, row.State)
			row.State = next
		}
	} else {
		table := stackTable(space)
		if row.Quantity == 0 {
			e = armoryUpdate(ctx, tx, "DELETE FROM "+table+" WHERE character_id=? AND slot=? AND template=? AND quantity=?", owner, slot, template, before)
		} else {
			e = armoryUpdate(ctx, tx, "UPDATE "+table+" SET quantity=? WHERE character_id=? AND slot=? AND template=? AND quantity=?", row.Quantity, owner, slot, template, before)
		}
		if e == nil && len(row.State) == 212 {
			next := bytes.Clone(row.State)
			binary.LittleEndian.PutUint32(next[6:], row.Quantity)
			if row.Quantity == 0 {
				_, e = tx.ExecContext(ctx, "DELETE FROM account_vault_stack_state WHERE character_id=? AND space=? AND slot=? AND template=?", owner, space, slot, template)
			} else {
				e = armoryUpdate(ctx, tx, "UPDATE account_vault_stack_state SET state=? WHERE character_id=? AND space=? AND slot=? AND template=? AND state=?", next, owner, space, slot, template, row.State)
				row.State = next
			}
		}
	}
	if e != nil {
		return out, e
	}
	if e = recordNightmareRecovery(ctx, tx, role, use); e != nil {
		return out, e
	}
	response = make([]byte, 32)
	response[0] = 1
	copy(response[1:12], raw[:11])
	if _, e = tx.ExecContext(ctx, "INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at) VALUES(?,?,?,?,?)", role, key, digest[:], response, now.UTC().Format(time.RFC3339Nano)); e != nil {
		return out, e
	}
	out.Item, out.Response = row, response
	return out, tx.Commit()
}
