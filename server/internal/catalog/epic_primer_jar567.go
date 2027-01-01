package catalog

import "fmt"

const EpicPrimerJar567 uint32 = 10421336

// The actual captured 56.7 C27 source is a legacy lottery with one virtual
// carrier; the carrier's authored smart group supplies the physical items.
func (t *UpgradeTicketCatalog) EpicPrimerJarPool567() ([]RaidReward, error) {
	if t == nil || t.archive == nil {
		return nil, fmt.Errorf("missing primer jar source")
	}
	jar, ok := t.StackableDef(EpicPrimerJar567)
	if !ok || jar.Kind != "[upgradable legacy]" || jar.Source.Path != "stackable/10421001/10421336.stk" || jar.MinimumLevel != 1 {
		return nil, fmt.Errorf("invalid primer jar")
	}
	raw := jar.Source.Cells
	if !roadInts(section(raw, "[int data]"), 10417884, 1000000, 1) || !roadInts(section(raw, "[fix upgrade]"), 0) {
		return nil, fmt.Errorf("unverified primer carrier")
	}
	for _, tag := range []string{"[lottery use cost]", "[lottery use material]", "[need material]", "[action type]", "[usable period]", "[expiration date]", "[action usable place]", "[minimum fame value]", "[impossible contents]"} {
		if len(section(raw, tag)) != 0 {
			return nil, fmt.Errorf("unexpected primer jar requirement %s", tag)
		}
	}
	virtual, ok := t.StackableDef(10417884)
	if !ok || virtual.Kind != "[virtual]" || !roadInts(section(virtual.Source.Cells, "[smart drop group id]"), 21459) || !roadInts(section(virtual.Source.Cells, "[etc]"), 1, 490000001, 10000, 1) {
		return nil, fmt.Errorf("invalid primer virtual carrier")
	}
	idx, err := newRaidRewardIndex(t.archive)
	if err != nil {
		return nil, err
	}
	pool, err := idx.carrier(21459, true)
	if err != nil {
		return nil, err
	}
	if len(pool) != 12 {
		return nil, fmt.Errorf("invalid primer pool size")
	}
	seen := map[uint32]bool{}
	for _, v := range pool {
		rule, e := t.EquipmentRule(v.Item)
		if e != nil || rule.Type != "[primer]" || rule.Rarity != 4 || rule.MinimumLevel != 115 || v.Stackable || v.Count != 1 || v.Weight != 20 || seen[v.Item] {
			return nil, fmt.Errorf("invalid epic primer candidate %d", v.Item)
		}
		seen[v.Item] = true
	}
	return pool, nil
}
