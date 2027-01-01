package characters

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// deliverSoloClearDirect is called inside a reserved settlement transaction.
// It preserves normal bag placement, account currencies, special inventory
// custody and sends only the actual bag overflow through the existing mail path.
func (s *Store) deliverSoloClearDirect(ctx context.Context, tx *sql.Tx, role int64, run string, items []MailAttachment) ([]MailAttachment, error) {
	var overflow []MailAttachment
	for i, a := range items {
		if !a.validGrowth() || a.Count == 0 {
			return nil, fmt.Errorf("invalid settlement award")
		}
		if !a.Equipment && IsStarShard567(a.Template) {
			if e := creditStarShard567(ctx, tx, role, a.Template, a.Count); e != nil {
				return nil, e
			}
			continue
		}
		if !a.Equipment && s.IsShopContract(a.Template) {
			if e := s.grantShopContract(ctx, tx, role, a.Template, a.Count); e != nil {
				return nil, e
			}
			continue
		}
		if _, e := tx.ExecContext(ctx, "SAVEPOINT solo_reward_place"); e != nil {
			return nil, e
		}
		used, e := usedBagSlots(ctx, tx, role)
		if e != nil {
			return nil, e
		}
		if a.Equipment {
			if a.Count != 1 {
				return nil, fmt.Errorf("settlement equipment must have count one")
			}
			e = s.placeMailedEquipment(ctx, tx, role, a, fmt.Sprintf("solo-clear:%s:%d", run, i), used)
		} else {
			lo, hi, ok := StackableSlotRange(a.Kind)
			if !ok {
				return nil, fmt.Errorf("settlement award page unresolved")
			}
			_, e = placeStackable(ctx, tx, role, a.Template, a.Count, a.StackLimit, lo, hi, used)
		}
		if e != nil {
			// Only known bag-full errors permit mail. A catalog/database/currency
			// error must roll back the entire clear and its receipt.
			if !strings.Contains(e.Error(), "bag full") {
				return nil, e
			}
			if _, e = tx.ExecContext(ctx, "ROLLBACK TO solo_reward_place"); e != nil {
				return nil, e
			}
			overflow = append(overflow, a)
		}
		if _, e = tx.ExecContext(ctx, "RELEASE solo_reward_place"); e != nil {
			return nil, e
		}
	}
	return overflow, nil
}
