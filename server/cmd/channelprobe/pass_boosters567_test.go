package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

func TestPassBoosters567(t *testing.T) {
	dir := os.Getenv("DNF_TEST_CATALOG_DIR")
	if dir == "" {
		t.Skip("set DNF_TEST_CATALOG_DIR to CN cache")
	}
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	cache := func(file string) *pvf.Archive {
		a, err := pvf.OpenScriptCache(filepath.Join(dir, file))
		check(err)
		a.SetPermanentItems(true)
		t.Cleanup(func() { a.Close() })
		return a
	}
	a, events := cache("scripts-conquest.db"), cache("events-56715.db")
	tickets, err := catalog.ImportUpgradeTicketCatalog(a)
	check(err)
	eq, err := catalog.NewPVFEquipmentLookup(a)
	check(err)
	passes, err := catalog.LoadCharacterPasses567(events)
	check(err)
	m, err := loadPassBoosters567(events, tickets, eq)
	check(err)
	contracts, err := catalog.ImportShopContracts(a)
	check(err)
	ctx := t.Context()
	for _, pass := range passes {
		t.Run(pass.Name, func(t *testing.T) {
			check := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			s, err := characters.Open(filepath.Join(t.TempDir(), "pass.sqlite"))
			check(err)
			defer s.Close()
			check(s.OpenGameplay(ctx))
			check(s.OpenPass567(ctx))
			check(s.OpenShopContracts(ctx, contracts))
			options := make([]byte, 12)
			options[4] = 255
			options[6] = byte(pass.Growth)
			role, err := s.Create(ctx, "Pass", byte(pass.Job), options)
			check(err)
			plan, err := characters.NewPassPlan567(pass, tickets)
			check(err)
			now := time.Now()
			_, err = s.ApplyPass567(ctx, role.ID, plan, characters.PassAction567{At: now, Bind: true})
			check(err)
			_, err = s.ApplyPass567(ctx, role.ID, plan, characters.PassAction567{At: now, Activate: true})
			check(err)
			result, err := s.ApplyPass567(ctx, role.ID, plan, characters.PassAction567{At: now, Claim: true, Track: 1, Level: 1})
			check(err)
			if result.Sent != 1 {
				t.Fatal(result)
			}
			mail, err := s.PendingCNMail(ctx, role.ID, true)
			check(err)
			if len(mail) != 1 || mail[0].Attachment.Template != pass.Rewards[1][0].Template {
				t.Fatal(mail)
			}
			check(s.ClaimCNMail(ctx, role.ID, []uint64{mail[0].ID}, true))
			processed := map[uint32]bool{}
			for _, track := range pass.Rewards {
				for _, reward := range track {
					id := reward.Template
					if !m.hasBox(id) || processed[id] {
						continue
					}
					processed[id] = true
					if id != pass.Rewards[1][0].Template {
						_, err = s.CollectStackableCount(ctx, role.ID, fmt.Sprint("booster-", id), id, reward.Count, 0, [2]uint16{65, 120})
						check(err)
					}
					all, err := s.Items(ctx, role.ID)
					check(err)
					var slot uint16
					for _, it := range all {
						if it.Space == 0 && it.Template == id {
							slot = it.Slot
						}
					}
					if slot < 65 || slot > 120 {
						t.Fatal(id, slot)
					}
					if m.boxes[id].job != 0 {
						bad := role
						bad.Growth = 0
						if _, _, err = m.open(s, bad, slot, id, 1); !errors.Is(err, characters.ErrPassRole567) {
							t.Fatal("invalid role", id, err)
						}
					}
					if _, _, err = m.open(s, role, slot, id, reward.Count+1); err == nil {
						t.Fatal("accepted overdraw", id)
					}
					used, got, err := m.open(s, role, slot, id, reward.Count)
					if err != nil || used.Quantity != 0 || len(got) == 0 {
						t.Fatal(id, used, err)
					}
					if _, _, err = m.open(s, role, slot, id, 1); err == nil {
						t.Fatal("accepted replay", id)
					}
					all, err = s.Items(ctx, role.ID)
					check(err)
					row := got[0]
					switch id {
					case 490719545, 490719546, 490719591, 490719592, 490719593:
						item, ok := findSlotItem(all, characters.CreatureSpace, row.Slot)
						if !ok || !m.isCreature(id) || item.Template != row.Template {
							t.Fatal(id, row)
						}
						if id <= 490719546 {
							if item.Creature == nil || item.Creature.Name == "" || row.Slot > 319 || row.Template != 400991361+(id-490719545) {
								t.Fatal(id, item)
							}
						} else if row.Slot < 320 || row.Slot > 375 || item.Creature != nil {
							t.Fatal(id, item)
						}
					case 42:
						if row.Template != 1 || row.Slot != 1 || row.Count != 10 {
							t.Fatal("revive coins", row)
						}
					case 490719555:
						if row.Template != 10362429 || row.Count != reward.Count*50 || row.Slot < 121 || row.Slot > 176 {
							t.Fatal(id, row)
						}
					case 490719565:
						active, e := s.ShopContracts(ctx, role.ID)
						check(e)
						if len(active) != 4 || len(got) != 4 {
							t.Fatal(active, got)
						}
						for _, c := range active {
							if c.Remaining < 15*86400-5 || c.Remaining > 15*86400 {
								t.Fatal(c)
							}
						}
					case 490719568, 490719569:
						if row.Slot < 289 || row.Slot > 360 || row.Count != 2 {
							t.Fatal(id, row)
						}
					default:
						t.Fatal("unexpected box", id)
					}
				}
			}
			if len(processed) != 8 {
				t.Fatal("incomplete pass", processed)
			}
		})
	}
}
