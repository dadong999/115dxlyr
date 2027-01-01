package characters

import (
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"encoding/json"
	"fmt"
)

type PrimerCraftResult567 struct {
	Item        Item
	Piece, Used uint32
}

func consumePrimerCost567(ctx context.Context, tx *sql.Tx, role int64, id, count uint32) error {
	if count == 0 {
		return fmt.Errorf("invalid primer cost")
	}
	if id == 0 {
		res, e := tx.ExecContext(ctx, "UPDATE wallets SET gold=gold-? WHERE character_id=? AND gold>=?", count, role, count)
		if e != nil {
			return e
		}
		n, e := res.RowsAffected()
		if e != nil || n != 1 {
			return fmt.Errorf("insufficient gold")
		}
		return nil
	}
	if slot := sharedSlotCN(id); slot != 0 {
		var configured bool
		if e := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='shared_material_slots_cn')").Scan(&configured); e != nil {
			return e
		}
		if configured {
			if e := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM shared_material_slots_cn WHERE template=? AND slot=?)", id, slot).Scan(&configured); e != nil {
				return e
			}
			if configured {
				_, e := debitSharedCN(ctx, tx, role, slot, id, count)
				return e
			}
		}
	}
	return consumeGuildStack(ctx, tx, role, id, int(count))
}

// This is the source-backed transaction only. It must not be bound to a
// guessed network command until the actual 56.7.15 craft request is captured.
func (s *Store) CraftPrimer567(ctx context.Context, role int64, output, route uint32, key string, r *catalog.PrimerPieces567, lookup func(uint32) (catalog.Item, bool)) (PrimerCraftResult567, bool, error) {
	var out PrimerCraftResult567
	if role <= 0 || key == "" || r == nil || lookup == nil {
		return out, false, fmt.Errorf("invalid primer craft identity")
	}
	recipe, ok := r.Recipes[output]
	if !ok || recipe.Output != output {
		return out, false, fmt.Errorf("unknown primer craft output")
	}
	costs, ok := recipe.Routes[route]
	if !ok || len(costs) != 3 {
		return out, false, fmt.Errorf("unknown primer craft route")
	}
	d, ok := lookup(output)
	if !ok || d.Stackable || d.Kind != "[primer]" || d.MinimumLevel != 115 {
		return out, false, fmt.Errorf("invalid primer output")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return out, false, e
	}
	defer tx.Rollback()
	a, e := explorerAccount(ctx, tx, role)
	if e != nil {
		return out, false, e
	}
	if _, e = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS primer_craft_receipt567(account TEXT NOT NULL,operation TEXT NOT NULL,role INTEGER NOT NULL,output INTEGER NOT NULL,route INTEGER NOT NULL,result TEXT NOT NULL,PRIMARY KEY(account,operation))`); e != nil {
		return out, false, e
	}
	var rr int64
	var oo, rt uint32
	var raw string
	e = tx.QueryRowContext(ctx, "SELECT role,output,route,result FROM primer_craft_receipt567 WHERE account=? AND operation=?", a, key).Scan(&rr, &oo, &rt, &raw)
	if e == nil {
		if rr != role || oo != output || rt != route {
			return out, false, fmt.Errorf("conflicting primer craft replay")
		}
		if e = json.Unmarshal([]byte(raw), &out); e != nil {
			return out, false, e
		}
		return out, true, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return out, false, e
	}
	if e = debitStarShard567(ctx, tx, role, recipe.Piece, recipe.Required); e != nil {
		return out, false, e
	}
	for _, v := range costs {
		if e = consumePrimerCost567(ctx, tx, role, v.ID, v.Count); e != nil {
			return out, false, e
		}
	}
	used, e := usedBagSlots(ctx, tx, role)
	if e != nil {
		return out, false, e
	}
	item, e := placeEquipment(ctx, tx, role, output, 0, "primer-craft:"+key, used)
	if e != nil {
		return out, false, e
	}
	out = PrimerCraftResult567{Item: item, Piece: recipe.Piece, Used: recipe.Required}
	payload, e := json.Marshal(out)
	if e != nil {
		return out, false, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO primer_craft_receipt567 VALUES(?,?,?,?,?,?)", a, key, role, output, route, string(payload)); e != nil {
		return out, false, e
	}
	return out, false, tx.Commit()
}
