package characters

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"time"
)

// C272 carries two addresses and ten reserved bytes, no item IDs. Resolve
// both templates under the same write lock that protects the eventual debit.
func enchantItems(ctx context.Context, tx *sql.Tx, role int64, beadSlot uint16, targetSpace byte, targetSlot uint16) (Item, Item, error) {
	bead := Item{Slot: beadSlot}
	target := Item{Space: targetSpace, Slot: targetSlot}
	err := tx.QueryRowContext(ctx, `SELECT b.template,b.quantity,i.id,i.template,i.durability,g.state
		FROM stackable_items b JOIN items i ON i.character_id=b.character_id
		LEFT JOIN item_growth g ON g.item_id=i.id
		WHERE b.character_id=? AND b.slot=? AND i.space=? AND i.slot=?
		AND (g.character_id IS NULL OR g.character_id=i.character_id)
		AND NOT EXISTS(SELECT 1 FROM items WHERE character_id=b.character_id AND space=0 AND slot=b.slot)
		AND (i.space<>0 OR NOT EXISTS(SELECT 1 FROM stackable_items WHERE character_id=i.character_id AND slot=i.slot))`,
		role, beadSlot, targetSpace, targetSlot).Scan(&bead.Template, &bead.Quantity, &target.ID, &target.Template, &target.Durability, &target.State)
	if err != nil {
		return Item{}, Item{}, fmt.Errorf("enchant inventory: %w", err)
	}
	if bead.Template <= 2 || bead.Template == math.MaxUint32 || bead.Quantity == 0 ||
		target.ID <= 0 || target.Template <= 2 || target.Template == math.MaxUint32 || bead.Template == target.Template {
		return Item{}, Item{}, fmt.Errorf("invalid enchant items")
	}
	// A creature is identified by its instance, even when its bag slot is
	// zero. Never charge a bead for an egg, a pet artifact or an orphan row.
	pet := SupportedCreature(target.Template, "[creature]")
	if pet != CreatureAddress(targetSpace, targetSlot) {
		return Item{}, Item{}, fmt.Errorf("invalid creature enchant target")
	}
	if pet {
		var key uint32
		if err := tx.QueryRowContext(ctx, "SELECT creature_key FROM item_creature WHERE item_id=?", target.ID).Scan(&key); err != nil || key == 0 {
			return Item{}, Item{}, fmt.Errorf("missing creature instance for enchantment")
		}
	}
	if target.State == nil {
		// Unmodified equipment has no growth row. The option table is kept
		// separately and is overlaid when projecting the live item record.
		target.State = make([]byte, 212)
		binary.LittleEndian.PutUint16(target.State, targetSlot)
		binary.LittleEndian.PutUint32(target.State[2:], target.Template)
		binary.LittleEndian.PutUint16(target.State[11:], target.Durability)
	} else if b := target.State; len(b) != 212 || binary.LittleEndian.Uint32(b[2:]) != target.Template ||
		b[13] != 0 || b[109] != 0 || b[19] > 4 || b[96] != 0 {
		return Item{}, Item{}, fmt.Errorf("invalid or protected enchant target")
	}
	return bead, target, nil
}

// EnchantResult represents exactly one of the C272 outcomes. A random title
// roll has Pool and Index. A regular bead has Card, Tier and whether the
// target title's previous random effect must be cleared.
type EnchantResult struct {
	Card  uint32
	Tier  byte
	Title bool
	Pool  uint16
	Index byte
}

func (r EnchantResult) valid(space byte, slot uint16) bool {
	// Stackable items currently have no per-instance upgrade metadata.
	// Their projected state[18] is zero, including for C272 requests.
	if r.Tier != 0 {
		return false
	}
	if CreatureAddress(space, slot) {
		return r.Pool == 0 && r.Index == 0 && !r.Title && r.Card > 2 && r.Card != math.MaxUint32
	}
	if r.Pool != 0 {
		return r.Index != 0 && r.Card == 0 && !r.Title && (space == 0 || slot == BodySlots["[title name]"])
	}
	return r.Index == 0 && r.Card > 2 && r.Card != math.MaxUint32 && (space == 0 || r.Title == (slot == BodySlots["[title name]"]))
}

func (r EnchantResult) apply(state []byte) []byte {
	if r.Pool != 0 {
		binary.LittleEndian.PutUint16(state[97:99], r.Pool)
		state[99], state[100] = r.Index, 0
		return state[97:100] // Original three-byte title receipts remain readable.
	}
	binary.LittleEndian.PutUint32(state[14:18], r.Card)
	state[18] = r.Tier
	var receipt [6]byte
	copy(receipt[:], state[14:19])
	if r.Title {
		clear(state[97:101])
		receipt[5] = 1
	}
	return receipt[:]
}

func savedEnchant(b []byte) EnchantResult {
	switch {
	case len(b) == 3:
		return EnchantResult{Pool: binary.LittleEndian.Uint16(b), Index: b[2]}
	case len(b) == 6 && b[5] <= 1:
		return EnchantResult{Card: binary.LittleEndian.Uint32(b), Tier: b[4], Title: b[5] == 1}
	}
	return EnchantResult{}
}

func enchantTargetSlot(space byte, slot uint16) bool {
	if CreatureAddress(space, slot) {
		// Pets in the bag and the currently active pet. The skin at 3/33
		// contributes appearance only, and 7/320+ is the artifact bag.
		return (space == CreatureSpace || slot == 26) && creatureFits("[creature]", space, slot)
	}
	switch space {
	case 0:
		return slot >= 9 && slot <= 64
	case 3:
		for _, worn := range BodySlots {
			if slot == worn {
				return true
			}
		}
	}
	return false
}

// EnchantTitle keeps the original title-only contract and replay identity.
func (s *Store) EnchantTitle(ctx context.Context, role int64, key string, body []byte, beadSlot uint16, titleSpace byte, titleSlot uint16,
	roll func(bead, title uint32) (uint16, byte, error)) (uint16, byte, bool, error) {
	if titleSpace != 0 && (titleSpace != 3 || titleSlot != BodySlots["[title name]"]) {
		return 0, 0, false, fmt.Errorf("invalid title enchant slot")
	}
	r, replayed, err := s.EnchantEquipment(ctx, role, key, body, beadSlot, titleSpace, titleSlot, func(bead, target uint32, _ byte) (EnchantResult, error) {
		if roll == nil {
			return EnchantResult{}, fmt.Errorf("missing title enchant rules")
		}
		pool, index, err := roll(bead, target)
		return EnchantResult{Pool: pool, Index: index}, err
	})
	if err == nil && r.Pool == 0 {
		return 0, 0, false, fmt.Errorf("expected a title enchant receipt")
	}
	return r.Pool, r.Index, replayed, err
}

// EnchantEquipment commits one [enchant waste] card or [auto enchant]
// title effect. The callback validates the actual templates, tier and
// character against the catalog and must not re-enter this Store. Replays
// precede inventory resolution so consuming the last bead is safe.
func (s *Store) EnchantEquipment(ctx context.Context, role int64, key string, body []byte, beadSlot uint16, targetSpace byte, targetSlot uint16,
	roll func(bead, target uint32, tier byte) (EnchantResult, error)) (EnchantResult, bool, error) {
	first, last, ok := StackableSlotRange("[enchant waste]")
	beadInBag := (beadSlot >= 3 && beadSlot <= 8) || (ok && beadSlot >= first && beadSlot <= last)
	if role <= 0 || strings.TrimSpace(key) == "" || !beadInBag || !enchantTargetSlot(targetSpace, targetSlot) ||
		len(body) != 16 || body[0] != 0 || binary.LittleEndian.Uint16(body[1:]) != beadSlot ||
		body[3] != targetSpace || binary.LittleEndian.Uint16(body[4:]) != targetSlot || [10]byte(body[6:]) != [10]byte{} {
		return EnchantResult{}, false, fmt.Errorf("invalid C272 enchant request")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return EnchantResult{}, false, err
	}
	defer tx.Rollback()
	// Both C272 kinds share this historical namespace. A retried packet must
	// not consume a different kind of bead that moved into the same slot.
	key = "title-enchant:" + key
	hash := sha256.Sum256(body)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, `INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at)
		SELECT id,?,?,x'',? FROM characters WHERE id=? AND account='local-stage1'
		ON CONFLICT(character_id,operation_key) DO NOTHING`, key, hash[:], now, role)
	if err != nil {
		return EnchantResult{}, false, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return EnchantResult{}, false, err
	} else if n == 0 {
		var saved []byte
		err := tx.QueryRowContext(ctx, `SELECT r.response FROM item_use_replay r JOIN characters c ON c.id=r.character_id
			WHERE c.id=? AND c.account='local-stage1' AND r.operation_key=? AND r.request_hash=?`, role, key, hash[:]).Scan(&saved)
		if err != nil {
			return EnchantResult{}, false, fmt.Errorf("invalid C272 enchant replay: %w", err)
		}
		r := savedEnchant(saved)
		if !r.valid(targetSpace, targetSlot) {
			return EnchantResult{}, false, fmt.Errorf("invalid saved enchant")
		}
		return r, true, nil
	}
	bead, target, err := enchantItems(ctx, tx, role, beadSlot, targetSpace, targetSlot)
	if err != nil {
		return EnchantResult{}, false, err
	}
	if roll == nil {
		return EnchantResult{}, false, fmt.Errorf("missing enchant rules")
	}
	r, err := roll(bead.Template, target.Template, 0)
	if err != nil {
		return EnchantResult{}, false, err
	}
	if !r.valid(targetSpace, targetSlot) {
		return EnchantResult{}, false, fmt.Errorf("invalid enchant outcome")
	}
	response := r.apply(target.State)
	debit := `UPDATE stackable_items SET quantity=quantity-1 WHERE character_id=? AND slot=? AND template=? AND quantity=? RETURNING 1`
	if bead.Quantity == 1 {
		debit = `DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity=? RETURNING 1`
	}
	var changed int
	if err = tx.QueryRowContext(ctx, debit, role, bead.Slot, bead.Template, bead.Quantity).Scan(&changed); err != nil {
		return EnchantResult{}, false, err
	}
	if err = tx.QueryRowContext(ctx, `INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?)
		ON CONFLICT(item_id) DO UPDATE SET state=excluded.state,updated_at=excluded.updated_at
		WHERE item_growth.character_id=excluded.character_id RETURNING 1`, target.ID, role, target.State, now).Scan(&changed); err != nil {
		return EnchantResult{}, false, err
	}
	if err = tx.QueryRowContext(ctx, `UPDATE item_use_replay SET response=? WHERE character_id=? AND operation_key=? RETURNING 1`,
		response, role, key).Scan(&changed); err != nil {
		return EnchantResult{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return EnchantResult{}, false, err
	}
	return r, false, nil
}
