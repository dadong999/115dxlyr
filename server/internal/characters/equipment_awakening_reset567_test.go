package characters

import (
	"bytes"
	"encoding/binary"
	"testing"

	"dnflocal/internal/catalog"
)

func TestAwakeningReset567(t *testing.T) {
	rules, err := catalog.LoadEquipmentAwaken567()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                        string
		equipment, material, amount uint32
		space                       byte
	}{
		{"radiant", 100401592, catalog.RadiantSoul567, 15, EventAccountInventorySpace567},
		{"shared", 100201089, 10361514, 20, catalog.SharedMaterialSpace},
		{"ordinary", 101001156, 10413522, 40, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, role := boosterStore(t)
			ctx := t.Context()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(s.OpenQuestsAndWallets(ctx))
			check(s.RestoreSharedMaterials(ctx, role, sharedFixture))
			check(s.PrepareEventAccountInventory567(ctx, role))
			gear := Item{Template: tc.equipment, Space: 0, Slot: 9, Durability: 60, State: make([]byte, 212)}
			binary.LittleEndian.PutUint16(gear.State, gear.Slot)
			binary.LittleEndian.PutUint32(gear.State[2:], gear.Template)
			binary.LittleEndian.PutUint16(gear.State[11:], gear.Durability)
			gear.State[197], gear.State[10] = 1, 12
			check(s.db.QueryRowContext(ctx, "INSERT INTO items(character_id,space,slot,template,durability,origin) VALUES(?,0,9,?,60,'reset') RETURNING id", role, tc.equipment).Scan(&gear.ID))
			_, err := s.db.ExecContext(ctx, "INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,'test')", gear.ID, role, gear.State)
			check(err)
			after := bytes.Clone(gear.State)
			after[197] = 0
			c := EquipUtilityCommit567{
				Role: role, Key: "reset", Hash: make([]byte, 32), Response: []byte{1, 0, 0, 0, 0, 0, 0, 0},
				Mode: "awake-reset", AwakenRules: rules,
				Changes: []EquipUtilityChange567{{Before: gear, State: after, NewDurability: gear.Durability}},
			}
			if tc.space == 0 {
				// A full material page leaves the awakening intact and the
				// receipt available for a subsequent successful attempt.
				for slot := 121; slot < 153; slot++ {
					_, err := s.db.ExecContext(ctx, "INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(?,?,?,1)", role, slot, 5000+slot)
					check(err)
				}
				if _, err := s.CommitEquipUtility567(ctx, c); err == nil {
					t.Fatal("retained no space for refund")
				}
				_, err = s.db.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND slot=131", role)
				check(err)
			}
			for _, replay := range []bool{false, true} {
				out, err := s.CommitEquipUtility567(ctx, c)
				check(err)
				if out.Replayed != replay {
					t.Fatal("incorrect reset receipt", out)
				}
			}
			var state []byte
			check(s.db.QueryRowContext(ctx, "SELECT state FROM item_growth WHERE item_id=?", gear.ID).Scan(&state))
			if !bytes.Equal(after, state) {
				t.Fatal("bad reset state")
			}
			var bagCount int
			check(s.db.QueryRowContext(ctx, "SELECT count(*) FROM stackable_items WHERE character_id=? AND template=?", role, tc.material).Scan(&bagCount))
			if tc.space != 0 && bagCount != 0 {
				t.Fatal("account refund leaked into equipment bag")
			}
			var list []Item
			switch tc.space {
			case catalog.SharedMaterialSpace:
				list, _, err = s.SharedMaterialRows(ctx, role)
			case EventAccountInventorySpace567:
				list, _, err = s.EventAccountInventory567(ctx, role)
			default:
				list, err = s.Items(ctx, role)
			}
			check(err)
			for _, row := range list {
				if row.Template == tc.material && row.Space == tc.space && row.Quantity == tc.amount && (tc.space != 0 || row.Slot == 131) {
					return
				}
			}
			t.Fatalf("refund missing in space %d, want %d of %d", tc.space, tc.amount, tc.material)
		})
	}
}

func TestAwakeningSharedLedger567(t *testing.T) {
	for _, ledger := range []string{"legacy", "native"} {
		t.Run(ledger, func(t *testing.T) {
			s, role := boosterStore(t)
			ctx := t.Context()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(s.OpenQuestsAndWallets(ctx))
			check(s.ConfigureNativeMaterialSlotsCN(ctx))
			if ledger == "native" {
				check(s.RestoreSharedMaterials(ctx, role, sharedFixture))
				// A stale pre-migration row must be invisible even when
				// the native balance has been fully consumed.
				_, err := s.db.ExecContext(ctx, "INSERT INTO account_materials_cn(account,template,quantity) SELECT account,10361514,80 FROM characters WHERE id=?", role)
				check(err)
			}
			_, err := s.GrantBagItem(ctx, role, "souls", 10361514, 20, 0, "[material]")
			check(err)
			rules, err := catalog.LoadEquipmentAwaken567()
			check(err)
			target := Item{Template: 100201089, Slot: 9, Durability: 60, State: make([]byte, 212)}
			binary.LittleEndian.PutUint16(target.State, target.Slot)
			binary.LittleEndian.PutUint32(target.State[2:], target.Template)
			binary.LittleEndian.PutUint16(target.State[11:], target.Durability)
			check(s.db.QueryRowContext(ctx, "INSERT INTO items(character_id,space,slot,template,durability,origin) VALUES(?,0,9,?,60,'test') RETURNING id", role, target.Template).Scan(&target.ID))
			_, err = s.db.ExecContext(ctx, "INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,'test')", target.ID, role, target.State)
			check(err)
			tuned := target
			tuned.State = bytes.Clone(target.State)
			tuned.State[197] = 1
			upgrade := EquipUtilityCommit567{
				Role: role, Key: "tune", Hash: make([]byte, 32), Response: []byte{1}, Mode: "awake",
				Changes: []EquipUtilityChange567{{Before: target, NewDurability: 60, ResultTemplate: target.Template, State: tuned.State}},
				Shared:  []EquipUtilitySharedDelta567{{Template: 10361514, Before: 20, Cost: 20}},
			}
			reset := EquipUtilityCommit567{
				Role: role, Key: "reset", Hash: make([]byte, 32), Response: []byte{1}, Mode: "awake-reset", AwakenRules: rules,
				Changes: []EquipUtilityChange567{{Before: tuned, NewDurability: 60, State: target.State}},
			}
			for _, c := range []EquipUtilityCommit567{upgrade, reset} {
				for _, replay := range []bool{false, true} {
					out, err := s.CommitEquipUtility567(ctx, c)
					check(err)
					if out.Replayed != replay {
						t.Fatalf("bad receipt %s: %+v", c.Mode, out)
					}
					visible, err := s.SharedMaterialsCN(ctx, role)
					check(err)
					var old, native uint32
					check(s.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(quantity),0) FROM account_materials_cn WHERE template=10361514").Scan(&old))
					check(s.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(quantity),0) FROM account_material_native WHERE template=10361514").Scan(&native))
					want := uint32(0)
					if c.Mode == "awake-reset" {
						want = 20
					}
					slot, _ := catalog.SharedMaterialSlot(10361514)
					if visible[slot-FirstSharedMaterialSlotCN] != want || (ledger == "legacy" && (old != want || native != 0)) || (ledger == "native" && (old != 80 || native != want)) {
						t.Fatalf("%s, replay %v: visible=%v old=%d native=%d", c.Mode, replay, visible, old, native)
					}
				}
			}
		})
	}
}
