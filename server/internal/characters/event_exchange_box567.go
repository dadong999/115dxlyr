package characters

import (
	"bytes"
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"encoding/json"
	"fmt"
)

// Exact current event sources: a fixed material box, a fixed title box and
// one native avatar-emblem selector. No reward or buy price is supplied by
// the client. Limit the selector to the published physical group.
func eventBoxRewards567(r *catalog.EventExchangeRules567, template, count, choice uint32) ([]catalog.Item, uint32, error) {
	if r == nil || !r.Ready(template) || count == 0 || count > 10000 {
		return nil, 0, fmt.Errorf("event box unavailable")
	}
	box := r.Items[template]
	if template == 490043858 {
		if count != 1 || choice == 0 {
			return nil, 0, fmt.Errorf("invalid event selector")
		}
		cells := box.Source.Cells
		for i := 0; i < len(cells); i++ {
			if cells[i].Text != "[stackable]" {
				continue
			}
			for j := i + 1; j+1 < len(cells) && cells[j].Type == 0; j += 2 {
				if cells[j+1].Type != 0 {
					return nil, 0, fmt.Errorf("bad event selection")
				}
				if uint32(cells[j].Value) == choice && cells[j+1].Value == 1 {
					it := r.Items[choice]
					if it.Kind != "[avatar emblem]" || !it.Stackable {
						return nil, 0, fmt.Errorf("incorrect emblem selection")
					}
					return []catalog.Item{it}, 1, nil
				}
			}
		}
		return nil, 0, fmt.Errorf("unknown event emblem selection")
	}
	if choice != 0 {
		return nil, 0, fmt.Errorf("unexpected event box choice")
	}
	var id, units uint32
	var group string
	switch template {
	case 490043850:
		id, units, group = 490043214, 300, "[etc]"
	case 490044461:
		id, units, group = 400331134, 1, "[equipment]"
	default:
		return nil, 0, fmt.Errorf("unsupported event box")
	}
	cells := box.Source.Cells
	ok := false
	for i := 0; i+7 < len(cells); i++ {
		if cells[i].Text == "[booster info]" && cells[i+1].Text == group && cells[i+2].Value == 1 && uint32(cells[i+3].Value) == id && cells[i+4].Value > 0 && uint32(cells[i+5].Value) == units && cells[i+6].Text == "[/"+group[1:] && cells[i+7].Text == "[/booster info]" {
			ok = true
			break
		}
	}
	if !ok {
		return nil, 0, fmt.Errorf("event box source not deterministic")
	}
	child, found := r.Items[id]
	if !found {
		return nil, 0, fmt.Errorf("event box child unavailable")
	}
	if template == 490043850 && (!child.Stackable || child.Kind != "[material]") || template == 490044461 && (child.Stackable || child.Kind != "[title name]") {
		return nil, 0, fmt.Errorf("wrong event box child type")
	}
	return []catalog.Item{child}, units, nil
}

type EventBoxResult567 struct {
	Used    Item
	Granted []BoosterGranted
}

func (s *Store) OpenEventExchangeBox567(ctx context.Context, role int64, r *catalog.EventExchangeRules567, slot uint16, template, count, choice uint32, key string, permits ...BoosterBatch567) (Item, []BoosterGranted, error) {
	var out EventBoxResult567
	if role <= 0 || key == "" || slot < 65 || slot > 120 || !batchAllowed567(template, count, permits) {
		return out.Used, nil, fmt.Errorf("invalid event box source")
	}
	children, units, e := eventBoxRewards567(r, template, count, choice)
	if e != nil {
		return out.Used, nil, e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return out.Used, nil, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS event_box_receipt567(role INTEGER NOT NULL,request_key TEXT NOT NULL,payload BLOB NOT NULL,result BLOB NOT NULL,PRIMARY KEY(role,request_key))"); e != nil {
		return out.Used, nil, e
	}
	payload, e := json.Marshal([]uint32{uint32(slot), template, count, choice})
	if e != nil {
		return out.Used, nil, e
	}
	var prev, data []byte
	e = tx.QueryRowContext(ctx, "SELECT payload,result FROM event_box_receipt567 WHERE role=? AND request_key=?", role, key).Scan(&prev, &data)
	if e == nil {
		if !bytes.Equal(prev, payload) {
			return out.Used, nil, fmt.Errorf("event box conflict")
		}
		if e = json.Unmarshal(data, &out); e != nil {
			return out.Used, nil, e
		}
		return out.Used, out.Granted, tx.Commit()
	} else if e != sql.ErrNoRows {
		return out.Used, nil, e
	}
	var level uint32
	if e = tx.QueryRowContext(ctx, "SELECT level FROM characters WHERE id=? AND account<>'' AND account NOT LIKE 'deleted:%'", role).Scan(&level); e != nil || int32(level) < r.Items[template].MinimumLevel {
		return out.Used, nil, fmt.Errorf("event box level")
	}
	out.Used = Item{Slot: slot, Template: template}
	if e = tx.QueryRowContext(ctx, "SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=?", role, slot, template).Scan(&out.Used.Quantity); e != nil || out.Used.Quantity < count {
		return out.Used, nil, fmt.Errorf("missing event box")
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
	for _, it := range children {
		if it.Stackable {
			lo, hi, ok := StackableSlotRange(it.Kind)
			if !ok {
				return out.Used, nil, fmt.Errorf("event box reward page")
			}
			total := uint64(count) * uint64(units)
			if total > uint64(^uint32(0)) {
				return out.Used, nil, fmt.Errorf("event reward overflow")
			}
			part, err := placeBoosterStacks567(ctx, tx, role, it.ID, uint32(total), it.StackLimit, lo, hi, used)
			if err != nil {
				return out.Used, nil, err
			}
			out.Granted = append(out.Granted, part...)
		} else {
			for n := uint32(0); n < count; n++ {
				origin := fmt.Sprintf("event-box567:%d:%s:%d", role, key, n)
				row, e := placeEquipment(ctx, tx, role, it.ID, it.Durability, origin, used)
				if e != nil {
					return out.Used, nil, e
				}
				out.Granted = append(out.Granted, BoosterGranted{Template: it.ID, Count: 1, Slot: row.Slot})
			}
		}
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
	if _, e = tx.ExecContext(ctx, "INSERT INTO event_box_receipt567 VALUES(?,?,?,?)", role, key, payload, data); e != nil {
		return out.Used, nil, e
	}
	return out.Used, out.Granted, tx.Commit()
}
