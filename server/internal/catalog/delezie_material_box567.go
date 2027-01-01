package catalog

import "fmt"

// Delezie material gift is sold by the ordinary and raid shops (100000998
// and 100000999). The terminal need-material/purchase-limit pair is the
// NPC purchase price and quota, not an additional inventory-opening cost.
// Keep the original script unchanged for checkout.
const DelezieMaterialBox567 uint32 = 10414462

func (t *UpgradeTicketCatalog) DelezieMaterialBoxRule567() (Item, BoosterEntry, error) {
	var zero Item
	var empty BoosterEntry
	if t == nil {
		return zero, empty, fmt.Errorf("missing material box catalog")
	}
	box, ok := t.StackableDef(DelezieMaterialBox567)
	if !ok || box.Source.Path != "stackable/10414001/10414462.stk" || box.Kind != "[booster]" || !box.Stackable || box.MinimumLevel != 1 {
		return zero, empty, fmt.Errorf("invalid Delezie material box")
	}
	c := box.Source.Cells
	n := len(c) - 9
	if n < 0 || c[n].Text != "[need material]" || c[n+3].Text != "[/need material]" || c[n+4].Text != "[purchase limit]" || c[n+5].Text != "character" || c[n+6].Text != "accumulate" || c[n+7].Type != 0 || c[n+7].Value != 1 || c[n+8].Text != "[/purchase limit]" {
		return zero, empty, fmt.Errorf("invalid purchase suffix")
	}
	cost, err := ShopMaterialCost(box.Source)
	if err != nil || len(cost) != 1 || cost[0].Template != 10406851 || cost[0].Amount != 400 {
		return zero, empty, fmt.Errorf("unexpected Delezie purchase price")
	}
	rule, err := ParseHistoryBooster567(box.Source)
	if err != nil || len(rule.Jobs) != 1 || rule.Jobs[0] != "[all]" || rule.CheckOwned || rule.NoRaid || rule.Material != 0 || rule.MaterialCount != 0 || len(rule.Pools) != 1 || len(rule.Pools[0]) != 1 || rule.Pools[0][0] != (BoosterEntry{Template: 10413522, Weight: 1000, Count: 16}) {
		return zero, empty, fmt.Errorf("unverified Delezie material reward: %v", err)
	}
	child, ok := t.StackableDef(rule.Pools[0][0].Template)
	if !ok || !child.Stackable || child.Kind != "[material]" || child.Source.Path != "stackable/10413001/10413522.stk" {
		return zero, empty, fmt.Errorf("missing Delezie reward definition")
	}
	return child, rule.Pools[0][0], nil
}
