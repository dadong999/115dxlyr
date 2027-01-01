package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
)

//go:embed equipment_awaken567.json
var equipmentAwaken567Data []byte

type awakenBlock567 struct {
	Rates     map[byte]uint32                       `json:"rates"`
	Materials map[uint32]map[byte]map[uint32]uint32 `json:"materials"`
	Refund    map[byte]map[uint32]uint32            `json:"refund"`
	Upgrades  map[uint32][]uint32                   `json:"upgrades"`
}
type EquipmentAwaken567 struct {
	Maximum byte
	byItem  map[uint32]awakenBlock567
}
type AwakenQuote567 struct {
	Maximum  byte
	Rate     uint32
	Cost     map[uint32]uint32
	Upgrades []uint32
}

func LoadEquipmentAwaken567() (EquipmentAwaken567, error) {
	var data struct {
		Source  string           `json:"fingerprint"`
		SHA     string           `json:"sha256"`
		Maximum byte             `json:"max"`
		Blocks  []awakenBlock567 `json:"blocks"`
	}
	if err := json.Unmarshal(equipmentAwaken567Data, &data); err != nil {
		return EquipmentAwaken567{}, err
	}
	if data.Source != "c2da8fa402148e40c5038da15f68cece68fcf57e220528c74d84d772b20cb3b6" || data.SHA != "0b9b39c42fe5f731298e2265330d7c94059172f5eb7cd48ebbc5f9a000e743ff" || data.Maximum != 3 || len(data.Blocks) != 21 {
		return EquipmentAwaken567{}, fmt.Errorf("awakening source mismatch")
	}
	out := EquipmentAwaken567{Maximum: data.Maximum, byItem: map[uint32]awakenBlock567{}}
	for _, block := range data.Blocks {
		for id := range block.Upgrades {
			if _, ok := out.byItem[id]; id == 0 || ok {
				return EquipmentAwaken567{}, fmt.Errorf("invalid awakening item index")
			}
			out.byItem[id] = block
		}
	}
	if len(out.byItem) != 1072 {
		return EquipmentAwaken567{}, fmt.Errorf("awakening index mismatch")
	}
	return out, nil
}
func (c EquipmentAwaken567) Quote(item uint32, level byte, group uint32) (AwakenQuote567, error) {
	block, ok := c.byItem[item]
	if !ok || level > c.Maximum {
		return AwakenQuote567{}, fmt.Errorf("unavailable awakening item/level")
	}
	upgrades := block.Upgrades[item]
	if level == c.Maximum && len(upgrades) == 0 {
		return AwakenQuote567{}, fmt.Errorf("equipment already at terminal awakening")
	}
	cost, ok := block.Materials[group][level]
	if !ok || len(cost) == 0 || block.Rates[level] != 100 {
		return AwakenQuote567{}, fmt.Errorf("missing or unsupported awakening quote")
	}
	return AwakenQuote567{Maximum: c.Maximum, Rate: block.Rates[level], Cost: cost, Upgrades: upgrades}, nil
}

// ProgressAwakening567 preserves a valid awakening when the successor has the
// same native refund schedule. Diregie/Michaela progression consumes the old
// awakening only when the successor does not retain the native equivalent;
// historical C# Cn115DiregieEquipmentUpgrade follows the same policy.
func (c EquipmentAwaken567) ProgressAwakening567(before, after uint32, level byte) (byte, error) {
	if level == 0 || before == after {
		return level, nil
	}
	old, ok := c.byItem[before]
	if !ok || level > c.Maximum {
		return 0, fmt.Errorf("unverified source awakening")
	}
	next, ok := c.byItem[after]
	if ok && maps.Equal(old.Refund[level], next.Refund[level]) {
		return level, nil
	}
	return 0, nil
}

// RefundForPrimer567 is the authored cumulative tune refund. It remains
// applicable at terminal tuning even when there is no successor upgrade.
func (c EquipmentAwaken567) RefundForPrimer567(item uint32, level byte) (map[uint32]uint32, error) {
	if level == 0 {
		return nil, nil
	}
	block, ok := c.byItem[item]
	if !ok || level > c.Maximum || len(block.Refund[level]) == 0 {
		return nil, fmt.Errorf("missing primer tuning refund")
	}
	return maps.Clone(block.Refund[level]), nil
}
