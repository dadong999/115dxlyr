package characters

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"math"

	"dnflocal/internal/catalog"
)

// CraftDnlOnce deducts the home bag first, then carried materials. The recipe,
// bonus, both inventories and replay receipt must all commit together.
func (s *Store) CraftDnlOnce(ctx context.Context, role int64, operation string, recipeNo, count uint32, lucky bool, lookup func(uint32) (string, bool, uint32, bool)) (uint32, bool, error) {
	recipe, ok := catalog.DnlRecipeByNo(recipeNo)
	if !ok || len(recipe.Results) == 0 || len(recipe.Materials) == 0 || count == 0 || count > 100 || role <= 0 || operation == "" {
		return 0, false, fmt.Errorf("invalid home craft request")
	}
	// Resolve templates before taking the SQLite connection. Roll the bonus
	// only into the proposed response. Retries return the original bonus.
	var bonus uint32
	grants := make([]DisjointGrant, 0, len(recipe.Results))
	for i, result := range recipe.Results {
		total := uint64(result.Count) * uint64(count)
		if i == 0 && lucky {
			bonus = uint32(total)
			total *= 2
		}
		if result.Item == 0 || total == 0 || total > math.MaxUint32 {
			return 0, false, fmt.Errorf("invalid home craft output")
		}
		grant := DisjointGrant{Template: result.Item, Count: uint32(total)}
		if recipe.Category != 1 {
			if lookup == nil {
				return 0, false, fmt.Errorf("missing home craft catalog")
			}
			kind, stackable, limit, found := lookup(result.Item)
			if !found || !stackable || kind == "" {
				return 0, false, fmt.Errorf("unknown home craft output %d", result.Item)
			}
			grant.Kind, grant.StackLimit = kind, limit
		}
		grants = append(grants, grant)
	}
	if err := s.openDnlSchema(ctx); err != nil {
		return 0, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	req := binary.LittleEndian.AppendUint32(nil, recipeNo)
	req = binary.LittleEndian.AppendUint32(req, count)
	bonus, replayed, err := reserveRewardRequest(ctx, tx, role, "dnl-craft:"+operation, req, bonus)
	if err != nil || replayed {
		return bonus, replayed, err
	}

	var costs []DungeonEntryCost
	for _, mat := range recipe.Materials {
		need := uint64(mat.Count) * uint64(count)
		if mat.Item == 0 || need == 0 || need > math.MaxUint32 {
			return 0, false, fmt.Errorf("invalid home craft cost")
		}
		var held uint32
		err = tx.QueryRowContext(ctx, "SELECT count FROM dnl_material_bag WHERE item_id=?", mat.Item).Scan(&held)
		if err != nil && err != sql.ErrNoRows {
			return 0, false, err
		}
		take := min(held, uint32(need))
		if take > 0 {
			if _, err = tx.ExecContext(ctx, "UPDATE dnl_material_bag SET count=count-? WHERE item_id=?", take, mat.Item); err != nil {
				return 0, false, err
			}
		}
		if left := uint32(need) - take; left > 0 {
			costs = append(costs, DungeonEntryCost{Amount: left, Alternatives: []DungeonEntryMaterial{{Template: mat.Item}}})
		}
	}
	if len(costs) > 0 {
		if _, err = planDungeonMaterials(ctx, tx, role, costs, true); err != nil {
			return 0, false, err
		}
	}
	if recipe.Category == 1 {
		if err = dnlCreditMaterialsTx(ctx, tx, grants); err != nil {
			return 0, false, err
		}
	} else if _, err = placeDisjointRewards(ctx, tx, role, grants); err != nil {
		return 0, false, err
	}
	if err = tx.Commit(); err != nil {
		return 0, false, err
	}
	return bonus, false, nil
}

func dnlCreditMaterialsTx(ctx context.Context, tx *sql.Tx, grants []DisjointGrant) error {
	for _, g := range grants {
		if g.Template == 0 || g.Count == 0 {
			return fmt.Errorf("invalid DNL material grant")
		}
		var total uint32
		err := tx.QueryRowContext(ctx, `INSERT INTO dnl_material_bag(item_id,count) VALUES(?,?)
                ON CONFLICT(item_id) DO UPDATE SET count=count+excluded.count RETURNING count`, g.Template, g.Count).Scan(&total)
		if err != nil {
			return err
		}
		if total > catalog.DnlMaterialMaxStack(g.Template) {
			return ErrDisjointBagFull
		}
	}
	var slots int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM dnl_material_bag WHERE count>0").Scan(&slots); err != nil {
		return err
	}
	if slots > DnlMaterialBagCap {
		return ErrDisjointBagFull
	}

	return nil
}
