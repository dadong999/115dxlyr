package catalog

import "sync"

// Cache the same authored PVF rule table used by C2259. A completed level
// remains valid in the saved state even when Quote rejects another operation.
var equipmentAwakeningWireRules567 = sync.OnceValues(LoadEquipmentAwaken567)

func EquipmentAwakeningLevelAllowed567(template uint32, level byte) bool {
	rules, err := equipmentAwakeningWireRules567()
	if err != nil || level == 0 || level > rules.Maximum {
		return false
	}
	_, ok := rules.byItem[template]
	return ok
}

// WornAwakeningAllowed567 verifies the saved adjustment against both its
// actual native template and the type of worn slot. Do not infer eligibility
// from primer rarity, a record offset or a legacy origin alone.
func WornAwakeningAllowed567(def Item, slot uint16, level byte) bool {
	if def.Stackable || !EquipmentAwakeningLevelAllowed567(def.ID, level) {
		return false
	}
	switch def.Kind {
	case "[weapon]":
		return slot == 12
	case "[coat]":
		return slot == 14
	case "[shoulder]":
		return slot == 15
	case "[pants]":
		return slot == 16
	case "[shoes]":
		return slot == 17
	case "[waist]":
		return slot == 18
	case "[amulet]":
		return slot == 19
	case "[wrist]":
		return slot == 20
	case "[ring]":
		return slot == 21
	case "[support]":
		return slot == 22
	case "[magic stone]":
		return slot == 23
	case "[earring]":
		return slot == 25
	case "[primer]":
		// The authored 115-level awakening rules include non-primeval
		// primers. Use the same wear classifier as inventory: ordinary
		// primers fit 38..48, whereas rarity 8 is restricted to 46..48.
		// A rarity-8 template is absent from the current awakening table.
		return OathSlotFits(def, slot, 115)
	}
	return false
}
