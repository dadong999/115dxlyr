package catalog

// Restrict the native carried/vault C44 route to ordinary finite HP/MP
// recovery consumables, not arbitrary waste, buffs, keys or special items.
// Actual current cash/hands_remy_shine.stk matches this rule.
func ParseVaultRecovery567(id uint32, s Script) (ShopMedicine, error) {
	m, e := ParseShopMedicine(id, s)
	if e != nil {
		return ShopMedicine{}, e
	}
	if len(section(s.Cells, "[hp recovery]")) == 0 && len(section(s.Cells, "[mp recovery]")) == 0 {
		return ShopMedicine{}, ErrUnsupportedMedicine
	}
	for _, tag := range []string{"[stat change]", "[stat change duration]", "[appendage group]", "[effect maintenance]", "[cooltime maintenance]", "[use effect]", "[quick slot auto use item]", "[inventory quick slot auto use]"} {
		if len(section(s.Cells, tag)) > 0 {
			return ShopMedicine{}, ErrUnsupportedMedicine
		}
	}
	// Gift is a transfer restriction, not a dungeon consumable restriction.
	// Do not ignore any different authored content gate.
	for _, t := range section(s.Cells, "[impossible contents]") {
		if t.Text != "gift" {
			return ShopMedicine{}, ErrUnsupportedMedicine
		}
	}
	return m, nil
}
