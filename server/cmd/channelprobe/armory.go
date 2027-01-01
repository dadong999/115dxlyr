package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
)

type armoryCatalog struct {
	eventDiscount bool
	equipment     *catalog.PVFEquipmentLookup
	npcs          map[uint32]bool // presence allows disjoint, true registers all levels
	maximum       uint32
	limits        map[string]map[int32]uint32
	initial       []characters.ArmoryCredit
	holy          map[uint32]bool
	ordinary      map[uint32]bool
	baseSet       map[uint32]uint32 // only [holy equipment select] gets a permanent stock floor
	costs         map[armoryRecipe]armoryCost
	creation      map[uint32]armoryCreateRecipe
	primerCosts   map[armoryRecipe]armoryCost
	primerAllowed map[uint32]bool
}

type armorySection struct {
	Name     string
	Values   []json.RawMessage
	Children []armorySection
}

func loadArmoryCatalog(archive *pvf.Archive, equipment *catalog.PVFEquipmentLookup) (*armoryCatalog, error) {
	if archive == nil || equipment == nil {
		return nil, nil
	}
	raw, err := archive.CachedRule("armory")
	if err != nil {
		return nil, err
	}
	var rules struct {
		Initial    []struct{ Item, Quantity uint32 }
		Categories map[string][]uint32
		Journal    []armorySection
		Transform  []armorySection
	}
	if err = json.Unmarshal(raw, &rules); err != nil {
		return nil, err
	}
	a := &armoryCatalog{equipment: equipment, npcs: make(map[uint32]bool), limits: make(map[string]map[int32]uint32), holy: make(map[uint32]bool)}
	a.baseSet = make(map[uint32]uint32)
	a.ordinary = map[uint32]bool{}
	for _, id := range rules.Categories["default group"] {
		a.ordinary[id] = true
	}
	a.costs = armoryCosts(rules.Transform)
	a.primerCosts = primerCosts567(rules.Transform)
	a.primerAllowed = map[uint32]bool{}
	for _, group := range []string{"oath group", "primer group"} {
		for _, id := range rules.Categories[group] {
			a.primerAllowed[id] = true
		}
	}
	a.creation, err = armoryCreateRecipes(rules.Journal, rules.Categories)
	if err != nil {
		return nil, err
	}
	for _, rule := range rules.Journal {
		v := rule.Values
		switch rule.Name {
		case "holy equipment select", "holy equipment enable check":
			// The first list names the twelve base sets. The second includes
			// ascended armor with no set index, e.g. the loose treasure pieces.
			for _, group := range rule.Children {
				var set uint32
				if rule.Name == "holy equipment select" {
					for _, f := range group.Children {
						if f.Name == "partset" && len(f.Values) == 1 {
							if json.Unmarshal(f.Values[0], &set) != nil {
								return nil, fmt.Errorf("invalid holy set")
							}
						}
					}
					if set < 16201 || set > 16212 {
						return nil, fmt.Errorf("unknown holy set %d", set)
					}
				}
				for _, list := range group.Children {
					if list.Name != "list" {
						continue
					}
					for _, rawID := range list.Values {
						var id uint32
						if json.Unmarshal(rawID, &id) != nil || id == 0 || id > math.MaxInt32 {
							return nil, fmt.Errorf("invalid holy equipment template")
						}
						a.holy[id] = true
						if set != 0 {
							if len(list.Values) != 11 || a.baseSet[id] != 0 {
								return nil, fmt.Errorf("invalid holy set items %d", set)
							}
							a.baseSet[id] = set
						}
					}
				}
			}
		case "max equipment count":
			if a.maximum != 0 || len(v) != 1 || json.Unmarshal(v[0], &a.maximum) != nil || a.maximum == 0 || a.maximum > math.MaxInt32 {
				return nil, fmt.Errorf("invalid armory maximum")
			}
		case "max equipment count by equipment type":
			if len(v)%3 != 0 {
				return nil, fmt.Errorf("incomplete armory limit")
			}
			for i := 0; i < len(v); i += 3 {
				var kind string
				var rarity int32
				var maximum uint32
				if json.Unmarshal(v[i], &kind) != nil || json.Unmarshal(v[i+1], &rarity) != nil || json.Unmarshal(v[i+2], &maximum) != nil ||
					kind == "" || rarity < 0 || maximum == 0 || maximum > math.MaxInt32 || a.limits[kind][rarity] != 0 {
					return nil, fmt.Errorf("invalid armory limit at %d", i)
				}
				if a.limits[kind] == nil {
					a.limits[kind] = make(map[int32]uint32)
				}
				a.limits[kind][rarity] = maximum
			}
		}
	}
	if a.maximum == 0 {
		return nil, fmt.Errorf("missing armory maximum")
	}
	seen := make(map[uint32]bool)
	for _, seed := range rules.Initial {
		eq, ok := equipment.Item(seed.Item)
		if !ok || seen[seed.Item] || seed.Quantity == 0 || seed.Quantity > math.MaxInt32 {
			return nil, fmt.Errorf("invalid armory seed %d", seed.Item)
		}
		seen[seed.Item] = true
		maximum, err := a.limit(eq)
		if err != nil {
			return nil, err
		}
		a.initial = append(a.initial, characters.ArmoryCredit{Template: seed.Item, Count: seed.Quantity, Maximum: maximum})
	}
	raw, err = archive.CachedRule("disjoint-npcs")
	if err != nil {
		return nil, err
	}
	var npcRules struct {
		NPCs []struct {
			ID           uint32
			DisjointItem int
		}
	}
	if err = json.Unmarshal(raw, &npcRules); err != nil {
		return nil, err
	}
	for _, npc := range npcRules.NPCs {
		if _, ok := a.npcs[npc.ID]; ok || npc.ID == 0 || (npc.DisjointItem != 0 && npc.DisjointItem != 1) {
			return nil, fmt.Errorf("invalid disjoint NPC %d", npc.ID)
		}
		a.npcs[npc.ID] = npc.DisjointItem == 1
	}
	if len(a.npcs) == 0 {
		return nil, fmt.Errorf("missing disjoint NPCs")
	}
	return a, nil
}

func (a *armoryCatalog) allows(npc uint32) bool {
	if a == nil {
		return false
	}
	_, ok := a.npcs[npc]
	return ok
}

func (a *armoryCatalog) journalWindow(npc uint32) bool {
	return npc == 400001692 && a.allows(npc)
}

func (a *armoryCatalog) registers(npc uint32) bool {
	return a != nil && (a.npcs[npc] || a.journalWindow(npc))
}

func (a *armoryCatalog) limit(equipment catalog.Item) (uint32, error) {
	overrides := a.limits[equipment.Kind]
	if overrides == nil {
		return a.maximum, nil
	}
	cells := equipment.Source.Cells
	for i, t := range cells {
		if t.Type == 3 && t.Text == "[rarity]" && i+1 < len(cells) && cells[i+1].Type == 0 {
			if n := overrides[cells[i+1].Value]; n != 0 {
				return n, nil
			}
			return a.maximum, nil
		}
	}
	return 0, fmt.Errorf("missing armory equipment rarity %d", equipment.ID)
}

// Each selected inventory slot represents one physical piece. Registration
// NPCs take all levels. Ordinary disassemblers also journal level 115 pieces.
func (a *armoryCatalog) credits(templates []uint32, npc uint32) ([]characters.ArmoryCredit, error) {
	if a == nil {
		return nil, nil
	}
	if !a.allows(npc) {
		return nil, fmt.Errorf("unknown disjoint NPC %d", npc)
	}
	register := a.registers(npc)
	var credits []characters.ArmoryCredit
	index := make(map[uint32]int, len(templates))
	for _, id := range templates {
		if i, ok := index[id]; ok {
			credits[i].Count++
			continue
		}
		eq, ok := a.equipment.Item(id)
		if !ok {
			return nil, fmt.Errorf("missing armory equipment %d", id)
		}
		if !register && eq.MinimumLevel != 115 {
			continue
		}
		maximum, err := a.limit(eq)
		if err != nil {
			return nil, err
		}
		index[id] = len(credits)
		credits = append(credits, characters.ArmoryCredit{Template: id, Count: 1, Maximum: maximum})
	}
	return credits, nil
}

// The five progress fields track currently worn armor in slot order.
// Never infer progress from inventory or previously registered pieces.
func (a *armoryCatalog) wornArmoryStages(items []characters.Item, index *sql.DB) ([5]uint32, error) {
	var stages [5]uint32
	kinds := [5]string{"[coat]", "[shoulder]", "[pants]", "[shoes]", "[waist]"}
	for _, it := range items {
		if it.Space != 3 || it.Slot < 14 || it.Slot > 18 {
			continue
		}
		slot := it.Slot - 14
		if a.holy[it.Template] {
			if eq, ok := a.equipment.Item(it.Template); ok && eq.Kind == kinds[slot] && eq.MinimumLevel == 115 {
				stages[slot] = 2
			}
			continue
		}
		// The script cache has no Diregie upgrade CTP. The CN index
		// distinguishes those pieces from ordinary epic armor.
		if index == nil {
			continue
		}
		var name string
		err := index.QueryRow("SELECT name FROM item WHERE id=? AND level=115 AND rarity=4 AND type=?", it.Template, kinds[slot]).Scan(&name)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return stages, err
		}
		if strings.HasPrefix(name, "侵蚀 : ") {
			stages[slot] = 1
		}
	}
	return stages, nil
}

func (a *armoryCatalog) snapshot(store *characters.Store, role int64, items []characters.Item, indexes ...*sql.DB) ([]byte, error) {
	if a == nil {
		return nil, nil
	}
	var index *sql.DB
	if len(indexes) > 0 {
		index = indexes[0]
	}
	stages, err := a.wornArmoryStages(items, index)
	if err != nil {
		return nil, err
	}
	stock, holy, err := store.ArmoryWithHoly(context.Background(), role, a.initial, a.baseSet, a.wornBaseSet)
	if err != nil {
		return nil, err
	}
	return gamewire.EquipmentArmory(stock, holy, stages)
}
