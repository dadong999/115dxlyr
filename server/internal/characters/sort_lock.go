package characters

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Sort-lock errors mirror the InvalidDataException cases thrown by the C#
// Cn115Storage.SetSortLock, which the handler turns into the native C705/C706
// failure body (code 19).
var (
	ErrSortLockAddress = errors.New("unsupported sort lock address")
	ErrSortLockEmpty   = errors.New("sort lock target is empty")
	ErrSortLockState   = errors.New("incomplete item state")
)

// sortLockSpace reports whether the C# handler accepts the address space.
// Cn110SortLockHandler allows 0/1/2/7/12/47/48/49 only.
func sortLockSpace(space byte) bool {
	switch space {
	case 0, 1, 2, 7, 12, 47, 48, 49:
		return true
	}
	return false
}

// sortLockWorn mirrors Cn110InventorySortLocks.Worn: worn gear (space 3) and the
// worn block inside space 47 (slots 200..208) can never be locked.
func sortLockWorn(space byte, slot int16) bool {
	if space == 3 {
		return true
	}
	return space == 47 && slot >= 200 && slot <= 208
}

// SetSortLock writes the CN110 sort-lock flag (byte 96 of the 212-byte item
// state) for the item at (space, slot). It mirrors Cn115Storage.SetSortLock:
// the address must be a supported space with a non-negative slot, worn items
// cannot be locked, the target slot must hold an item, and the item must carry
// a complete 212-byte growth state.
func (s *Store) SetSortLock(ctx context.Context, role int64, space byte, slot int16, enabled bool) error {
	if !sortLockSpace(space) || slot < 0 {
		return ErrSortLockAddress
	}
	if enabled && sortLockWorn(space, slot) {
		return ErrSortLockAddress
	}
	var itemID int64
	err := s.db.QueryRowContext(ctx,
		"SELECT id FROM items WHERE character_id=? AND space=? AND slot=?",
		role, space, slot).Scan(&itemID)
	if err == sql.ErrNoRows {
		return ErrSortLockEmpty
	}
	if err != nil {
		return err
	}
	var state []byte
	err = s.db.QueryRowContext(ctx,
		"SELECT state FROM item_growth WHERE item_id=? AND character_id=?",
		itemID, role).Scan(&state)
	if err == sql.ErrNoRows {
		return ErrSortLockState
	}
	if err != nil {
		return err
	}
	if len(state) != 212 {
		return ErrSortLockState
	}
	updated := append([]byte(nil), state...)
	if enabled {
		updated[96] = 1
	} else {
		updated[96] = 0
	}
	res, err := s.db.ExecContext(ctx,
		"UPDATE item_growth SET state=?, updated_at=? WHERE item_id=? AND character_id=?",
		updated, time.Now().UTC().Format(time.RFC3339Nano), itemID, role)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("sort lock update touched no row")
	}
	return nil
}

// SortLocked reports whether the item at (space, slot) currently carries the
// sort-lock flag. It is used by tests and by the bag-sort guard.
func (s *Store) SortLocked(ctx context.Context, role int64, space byte, slot int16) (bool, error) {
	var state []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT g.state FROM item_growth g JOIN items i ON i.id=g.item_id
		 WHERE g.character_id=? AND i.character_id=? AND i.space=? AND i.slot=?`,
		role, role, space, slot).Scan(&state)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return len(state) == 212 && state[96] != 0, nil
}
