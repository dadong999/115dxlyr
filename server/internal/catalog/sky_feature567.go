package catalog

import (
	"crypto/rand"
	"dnflocal/internal/pvf"
	"fmt"
	"math/big"
)

const SkyAccountReward567 uint32 = 10415190

type SkyRewardCandidate567 struct{ Item, Weight, Quantity uint32 }
type SkyReward567 struct{ Item, Count uint32 }
type SkyFeature567 struct {
	Rules     SkyExploration567
	Items     map[uint32]Item
	Pools     map[byte][][]SkyRewardCandidate567
	validated bool
}

func (f *SkyFeature567) Valid() bool { return f != nil && f.validated }
func LoadSkyFeature567(a *pvf.Archive) (*SkyFeature567, error) {
	if a == nil || a.Snapshot().Checksum != "74dbf5424fa01c0336f8c5b9528b09ebd01fb2d9313a38957aecff22b12c508f" || a.PermanentItems() {
		return nil, fmt.Errorf("sky requires exact original 567 source")
	}
	rules, e := LoadSkyExploration567(a)
	if e != nil {
		return nil, e
	}
	if rules.Source != "ae36dbe317d1064dbe281b714c80f5a01eda0c238b9f76ca6e49cca7150e79f7" {
		return nil, fmt.Errorf("sky CTP digest mismatch")
	}
	f := &SkyFeature567{Rules: rules, Items: map[uint32]Item{}, Pools: map[byte][][]SkyRewardCandidate567{}}
	for id, def := range skySource567 {
		s, e := ReadScript(a, def.Path)
		if e != nil || s.SHA256 != def.SHA {
			return nil, fmt.Errorf("sky source mismatch %d: %v", id, e)
		}
		it, e := ProjectBoxItem(id, s, true)
		if e != nil || !it.Stackable {
			return nil, fmt.Errorf("sky invalid item %d: %v", id, e)
		}
		f.Items[id] = it
	}
	if !roadInts(section(f.Items[SkyAccountReward567].Source.Cells, "[stack in account inventory]"), 1) {
		return nil, fmt.Errorf("missing account reward classification")
	}
	for k, r := range rules.Routes {
		for _, c := range []SkyCost567{r.Material, r.Ticket, rules.Accelerate} {
			if f.Items[c.Item].Kind != "[material]" || c.Count == 0 {
				return nil, fmt.Errorf("invalid sky material")
			}
		}
		it := f.Items[r.RewardBooster]
		if it.Kind != "[booster]" {
			return nil, fmt.Errorf("invalid sky reward booster")
		}
		c := it.Source.Cells
		for i := 0; i < len(c); i++ {
			if c[i].Text != "[etc]" {
				continue
			}
			start := i + 1
			i = start
			for i < len(c) && c[i].Type == 0 {
				i++
			}
			if i >= len(c) || c[i].Text != "[/etc]" || i-start < 4 || (i-start-1)%3 != 0 || c[start].Value != 1 {
				return nil, fmt.Errorf("invalid sky group")
			}
			var rows []SkyRewardCandidate567
			for j := start + 1; j < i; j += 3 {
				id, w, n := c[j].Value, c[j+1].Value, c[j+2].Value
				if w <= 0 || n <= 0 || id != -1 && (id <= 0 || !f.Items[uint32(id)].Stackable) {
					return nil, fmt.Errorf("unknown sky candidate %d", id)
				}
				if id == -1 {
					id = 0
				}
				rows = append(rows, SkyRewardCandidate567{uint32(id), uint32(w), uint32(n)})
			}
			f.Pools[k] = append(f.Pools[k], rows)
		}
		if len(f.Pools[k]) != 5 {
			return nil, fmt.Errorf("sky reward group count")
		}
	}
	// Validate the only nested booster: a single deterministic material outcome.
	c := section(f.Items[10407640].Source.Cells, "[etc]")
	if !roadInts(c, 1, 10362429, 10000, 1) || f.Items[10362429].Kind != "[material]" {
		return nil, fmt.Errorf("invalid nested sky reward")
	}
	f.validated = true
	return f, nil
}
func (f *SkyFeature567) Rewards(route byte) ([]SkyReward567, error) {
	if !f.Valid() {
		return nil, fmt.Errorf("sky rules not verified")
	}
	rows := f.Pools[route]
	if len(rows) != 5 {
		return nil, fmt.Errorf("unknown sky route")
	}
	out := []SkyReward567{}
	for _, pool := range rows {
		var total uint64
		for _, c := range pool {
			total += uint64(c.Weight)
		}
		v, e := rand.Int(rand.Reader, new(big.Int).SetUint64(total))
		if e != nil {
			return nil, e
		}
		n := v.Uint64()
		for _, c := range pool {
			if n < uint64(c.Weight) {
				if c.Item != 0 {
					out = append(out, SkyReward567{c.Item, c.Quantity})
				}
				break
			}
			n -= uint64(c.Weight)
		}
	}
	return out, nil
}

// Event account bag also contains the physical sky reward; unlike shop coins this is not an exchange tender.
// RadiantSoul567 is explicitly [stack in account inventory] in the
// native 56.7.15 10415191.stk; its migrated count is in space44, not space36.
const RadiantSoul567 uint32 = 10415191

func EventAccountStack567(id uint32) bool {
	return EventExchangeCurrency567(id) || id == SkyAccountReward567 || id == RadiantSoul567
}
