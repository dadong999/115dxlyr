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

type EquipUtilityChange567 struct {
	Before         Item
	NewDurability  uint16
	ResultTemplate uint32
	State          []byte
}
type EquipUtilitySharedDelta567 struct{ Template, Before, Cost uint32 }
type EquipUtilityEventDelta567 struct {
	Template, Before, Cost uint32
	Slot                   uint16
	State                  []byte
}
type EquipUtilityCommit567 struct {
	Role                 int64
	Key                  string
	Hash                 []byte
	Response             []byte
	Mode                 string
	AwakenRules          catalog.EquipmentAwaken567
	Changes              []EquipUtilityChange567
	Materials            []StackableDelta
	Shared               []EquipUtilitySharedDelta567
	Event                []EquipUtilityEventDelta567
	GoldBefore, GoldCost uint32
}

func ExchangeInheritanceCore567(target, other []byte) ([]byte, error) {
	if len(target) != 212 || len(other) != 212 || target[60] > 2 || other[60] > 2 || target[19] > 4 || other[19] > 4 || target[87] > 127 || other[87] > 127 {
		return nil, fmt.Errorf("invalid inheritance state")
	}
	if target[13] != 0 || other[13] != 0 || target[109] != 0 || other[109] != 0 || target[96] != 0 || other[96] != 0 {
		return nil, fmt.Errorf("locked or sealed inheritance equipment")
	}
	// The legacy exchange also validates and moves attached fusion instances.
	// The V7 model has no verified corresponding attached-instance table;
	// refuse those pairs rather than destroying or duplicating the stone.
	if binary.LittleEndian.Uint32(target[124:128]) != 0 || binary.LittleEndian.Uint32(other[124:128]) != 0 || target[123]&4 != 0 || other[123]&4 != 0 {
		return nil, fmt.Errorf("attached fusion requires separate verified migration")
	}
	if binary.LittleEndian.Uint32(other[14:18]) == 0xffffffff {
		return nil, fmt.Errorf("invalid enchant")
	}
	out := bytes.Clone(target)
	out[10] = (target[10] & 0xe0) | (other[10] & 0x1f)
	copy(out[14:22], other[14:22])
	copy(out[60:69], other[60:69])
	out[87] = other[87]
	copy(out[121:123], other[121:123])
	out[123] |= 2
	copy(out[175:185], other[175:185])
	return out, nil
}

// Atomic utility commit. Header/address, item identity, remaining durability,
// exact existing 212-byte data and all payments are compared inside one
// transaction. Existing growth/imprint/random options are untouched, except
// the native explicitly exchanged inheritance fields or repair durability.
func (s *Store) CommitEquipUtility567(ctx context.Context, c EquipUtilityCommit567) (EnhanceResult, error) {
	var result EnhanceResult
	if c.Role <= 0 || c.Key == "" || len(c.Hash) != 32 || len(c.Response) == 0 || c.Response[0] != 1 || len(c.Changes) == 0 || len(c.Changes) > 512 || c.GoldCost > c.GoldBefore {
		return result, fmt.Errorf("invalid utility receipt")
	}
	seen := map[int64]bool{}
	var refunds map[uint32]uint32
	for i, change := range c.Changes {
		b := change.Before
		if b.ID <= 0 || seen[b.ID] || b.Template == 0 || b.Quantity != 0 || (b.Space != 0 && b.Space != 3) || b.Slot > 32767 {
			return result, fmt.Errorf("invalid utility equipment")
		}
		seen[b.ID] = true
		if len(b.State) != 0 && len(b.State) != 212 {
			return result, fmt.Errorf("invalid equipment state")
		}
		if len(b.State) == 212 && binary.LittleEndian.Uint32(b.State[2:6]) != b.Template {
			return result, fmt.Errorf("equipment state identity mismatch")
		}
		switch c.Mode {
		case "repair":
			if change.ResultTemplate != 0 || change.NewDurability <= b.Durability || len(change.State) != len(b.State) {
				return result, fmt.Errorf("invalid repair result")
			}
			if len(b.State) == 212 {
				expected := bytes.Clone(b.State)
				binary.LittleEndian.PutUint16(expected[11:13], change.NewDurability)
				if !bytes.Equal(expected, change.State) {
					return result, fmt.Errorf("repair would modify non-durability state")
				}
			}
		case "awake-reset":
			if len(c.Changes) != 1 || len(b.State) != 212 || b.State[13] != 0 || b.State[109] != 0 || b.State[197] == 0 ||
				change.NewDurability != b.Durability || change.ResultTemplate != 0 || c.GoldCost != 0 || len(c.Materials)+len(c.Shared)+len(c.Event) != 0 {
				return result, fmt.Errorf("invalid awakening reset")
			}
			expected := bytes.Clone(b.State)
			expected[197] = 0
			if !bytes.Equal(expected, change.State) {
				return result, fmt.Errorf("reset would alter non-awakening state")
			}
			var err error
			refunds, err = c.AwakenRules.RefundForPrimer567(b.Template, b.State[197])
			if err != nil {
				return result, err
			}
		case "awake":
			if len(c.Changes) != 1 || len(b.State) != 212 || change.NewDurability != b.Durability || change.ResultTemplate == 0 || b.State[13] != 0 || b.State[109] != 0 || b.State[197] > 3 {
				return result, fmt.Errorf("invalid equipment awakening")
			}
			expected := bytes.Clone(b.State)
			if change.ResultTemplate == b.Template {
				if b.State[197] >= 3 {
					return result, fmt.Errorf("awakening terminal")
				}
				expected[197]++
			} else {
				if b.State[197] != 3 {
					return result, fmt.Errorf("invalid awakening promotion")
				}
				binary.LittleEndian.PutUint32(expected[2:6], change.ResultTemplate)
				expected[197] = 0
				expected[123] &= 0xcf
			}
			if !bytes.Equal(expected, change.State) {
				return result, fmt.Errorf("awakening would alter non-awakening state")
			}
		case "inherit":
			if change.ResultTemplate != 0 || len(c.Changes)%2 != 0 || change.NewDurability != b.Durability {
				return result, fmt.Errorf("invalid inheritance batch")
			}
			other := c.Changes[i^1].Before.State
			expected, e := ExchangeInheritanceCore567(b.State, other)
			if e != nil {
				return result, e
			}
			if !bytes.Equal(expected, change.State) {
				return result, fmt.Errorf("inheritance fields differ")
			}
		default:
			return result, fmt.Errorf("unknown equipment utility")
		}
	}
	materials := map[uint16]bool{}
	for _, d := range c.Materials {
		if d.Slot < 3 || d.Template == 0 || d.Before <= d.After || materials[d.Slot] {
			return result, fmt.Errorf("invalid utility payment")
		}
		materials[d.Slot] = true
	}
	sharedSeen := map[uint32]bool{}
	for _, d := range c.Shared {
		if _, ok := catalog.SharedMaterialSlot(d.Template); !ok || sharedSeen[d.Template] || d.Cost == 0 || d.Cost > d.Before {
			return result, fmt.Errorf("invalid utility shared payment")
		}
		sharedSeen[d.Template] = true
	}
	eventSeen := map[uint32]bool{}
	for _, d := range c.Event {
		if c.Mode != "awake" || d.Template != catalog.RadiantSoul567 || eventSeen[d.Template] || d.Cost == 0 || d.Cost > d.Before || d.Slot >= 64 ||
			(len(d.State) != 0 && (len(d.State) != 212 || binary.LittleEndian.Uint16(d.State) != d.Slot || binary.LittleEndian.Uint32(d.State[2:]) != d.Template || binary.LittleEndian.Uint32(d.State[6:]) != d.Before)) {
			return result, fmt.Errorf("invalid utility event payment")
		}
		eventSeen[d.Template] = true
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return result, e
	}
	defer tx.Rollback()
	var hash, response []byte
	e = tx.QueryRowContext(ctx, `SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?`, c.Role, c.Key).Scan(&hash, &response)
	if e == nil {
		if !bytes.Equal(hash, c.Hash) {
			return result, fmt.Errorf("utility receipt conflict")
		}
		return EnhanceResult{Response: response, Replayed: true}, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return result, e
	}
	var owned bool
	if e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM characters WHERE id=? AND account<>'' AND account NOT LIKE 'deleted:%')`, c.Role).Scan(&owned); e != nil || !owned {
		return result, fmt.Errorf("utility owner mismatch")
	}
	for _, change := range c.Changes {
		b := change.Before
		var state []byte
		var dur uint16
		var temp uint32
		if e = tx.QueryRowContext(ctx, `SELECT i.template,i.durability,g.state FROM items i LEFT JOIN item_growth g ON i.id=g.item_id AND i.character_id=g.character_id WHERE i.id=? AND i.character_id=? AND i.space=? AND i.slot=?`, b.ID, c.Role, b.Space, b.Slot).Scan(&temp, &dur, &state); e != nil {
			return result, e
		}
		if temp != b.Template || dur != b.Durability || !bytes.Equal(state, b.State) {
			return result, fmt.Errorf("utility target changed")
		}
	}
	for _, d := range c.Materials {
		var changed sql.Result
		if d.After == 0 {
			changed, e = tx.ExecContext(ctx, `DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity=?`, c.Role, d.Slot, d.Template, d.Before)
		} else {
			changed, e = tx.ExecContext(ctx, `UPDATE stackable_items SET quantity=? WHERE character_id=? AND slot=? AND template=? AND quantity=?`, d.After, c.Role, d.Slot, d.Template, d.Before)
		}
		if e != nil {
			return result, e
		}
		if n, _ := changed.RowsAffected(); n != 1 {
			return result, fmt.Errorf("utility payment changed")
		}
	}
	for _, d := range c.Shared {
		// The account owner selects exactly one ledger. Recheck it under
		// the transaction so a zero native balance never spends legacy rows.
		balance, active, err := sharedBalanceCN(ctx, tx, c.Role, d.Template)
		if err != nil {
			return result, err
		}
		if !active || balance.Quantity != d.Before {
			return result, fmt.Errorf("shared material balance changed or unavailable")
		}
		if err = debitSharedDeltaCN(ctx, tx, c.Role, StackableDelta{Slot: balance.Slot, Template: d.Template, Before: d.Before, After: d.Before - d.Cost}); err != nil {
			return result, err
		}
	}
	if len(c.Event) > 0 {
		account, active, err := eventInventoryAccount567(ctx, tx, c.Role)
		if err != nil {
			return result, err
		}
		if !active {
			return result, fmt.Errorf("event material ledger unavailable")
		}
		for _, d := range c.Event {
			var balance uint32
			var state []byte
			err = tx.QueryRowContext(ctx, "SELECT count,state FROM event_inventory_items567 WHERE account=? AND slot=? AND template=?", account, d.Slot, d.Template).Scan(&balance, &state)
			if err != nil || balance != d.Before || !bytes.Equal(state, d.State) {
				return result, fmt.Errorf("event material balance changed")
			}
			if _, err = eventInventoryChange567(ctx, tx, account, d.Template, -int64(d.Cost)); err != nil {
				return result, err
			}
		}
	}
	if len(refunds) > 0 {
		// Use the same native account ledgers as the payment path (space 36
		// and space 44). Ordinary refunds must fit an unlocked material slot.
		used, err := usedBagSlots(ctx, tx, c.Role)
		if err != nil {
			return result, err
		}
		lo, hi, _ := catalog.StackableSlotRange("[material]")
		for id, count := range refunds {
			if id == 0 || count == 0 {
				return result, fmt.Errorf("invalid awakening refund rule")
			}
			if _, shared := catalog.SharedMaterialSlot(id); shared {
				_, active, err := creditSharedCN(ctx, tx, c.Role, id, count)
				if err != nil {
					return result, err
				}
				if !active {
					return result, fmt.Errorf("shared awakening refund ledger unavailable")
				}
				continue
			}
			if _, err := placeStackable(ctx, tx, c.Role, id, count, 0, lo, hi, used); err != nil {
				return result, fmt.Errorf("awakening refund: %w", err)
			}
		}
	}
	if c.GoldCost > 0 {
		res, e := tx.ExecContext(ctx, `UPDATE wallets SET gold=gold-? WHERE character_id=? AND gold=?`, c.GoldCost, c.Role, c.GoldBefore)
		if e != nil {
			return result, e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return result, fmt.Errorf("utility wallet changed")
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, change := range c.Changes {
		b := change.Before
		template := b.Template
		if c.Mode == "awake" {
			template = change.ResultTemplate
		}
		if _, e = tx.ExecContext(ctx, `UPDATE items SET durability=?,template=? WHERE id=? AND character_id=?`, change.NewDurability, template, b.ID, c.Role); e != nil {
			return result, e
		}
		if len(change.State) == 212 {
			res, e := tx.ExecContext(ctx, `UPDATE item_growth SET state=?,updated_at=? WHERE item_id=? AND character_id=?`, change.State, now, b.ID, c.Role)
			if e != nil {
				return result, e
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return result, fmt.Errorf("utility growth missing")
			}
		}
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at) VALUES(?,?,?,?,?)`, c.Role, c.Key, c.Hash, c.Response, now); e != nil {
		return result, e
	}
	return EnhanceResult{Response: bytes.Clone(c.Response)}, tx.Commit()
}
