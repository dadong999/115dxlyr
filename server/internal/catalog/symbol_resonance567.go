package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sort"

	"dnflocal/internal/pvf"
)

type SymbolResonanceLevelRule struct {
	Weight       int
	SuccessRate  int
	Cost         uint32
}

type SymbolResonanceStep struct {
	Type  byte
	Grade byte
	Level byte
	Fame  uint32
}

type SymbolResonanceFailReward struct {
	Item  uint32
	Count uint32
}

// SymbolResonance567Catalog mirrors PvfSymbolEmblemResonanceCatalog.
type SymbolResonance567Catalog struct {
	RulesHash             string
	CostItemID            uint32
	MultiColorCost        uint32
	MultiColorRate        int
	DuplicateBonusRate    int
	FailReward            SymbolResonanceFailReward
	ComboRates            []int
	rules                 map[[2]byte]SymbolResonanceLevelRule
	stepsByType           [5][]SymbolResonanceStep
}

func LoadSymbolResonance567Catalog(a *pvf.Archive) (*SymbolResonance567Catalog, error) {
	if a == nil {
		return nil, fmt.Errorf("symbol resonance catalog requires PVF archive")
	}
	res, err := a.CachedCompiledTable(emblemSystemPrefix + "symbolemblemresonancesystem.ctp")
	if err != nil {
		return nil, err
	}
	sym, err := a.CachedCompiledTable(emblemSystemPrefix + "symbolemblemsystem.ctp")
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(res.SHA256 + ":" + sym.SHA256))
	out := &SymbolResonance567Catalog{
		RulesHash: hex.EncodeToString(sum[:]),
		rules:     map[[2]byte]SymbolResonanceLevelRule{},
	}
	readMap := func(rootName, valueTag string) (map[[2]byte]int, error) {
		roots := ctpRoots(res, rootName)
		if len(roots) != 1 {
			return nil, fmt.Errorf("symbol resonance: missing or duplicate root %s", rootName)
		}
		outMap := map[[2]byte]int{}
		opts, err := ctpChildren(res, roots[0], "[option]")
		if err != nil {
			return nil, err
		}
		for _, opt := range opts {
			g, err := ctpOneInt(res, opt, "[grade]")
			if err != nil {
				return nil, err
			}
			l, err := ctpOneInt(res, opt, "[level]")
			if err != nil {
				return nil, err
			}
			v, err := ctpOneInt(res, opt, valueTag)
			if err != nil {
				return nil, err
			}
			if g < 0 || g > 255 || l < 1 || l > 255 || v < math.MinInt32 || v > math.MaxInt32 {
				return nil, fmt.Errorf("symbol resonance: invalid %s entry", rootName)
			}
			key := [2]byte{byte(g), byte(l)}
			if _, dup := outMap[key]; dup {
				return nil, fmt.Errorf("symbol resonance: duplicate %s key", rootName)
			}
			outMap[key] = int(v)
		}
		return outMap, nil
	}
	weights, err := readMap("[resonance button weight]", "[weight]")
	if err != nil {
		return nil, err
	}
	rates, err := readMap("[resonance success rate]", "[rate]")
	if err != nil {
		return nil, err
	}
	costs, err := readMap("[resonance cost]", "[cost]")
	if err != nil {
		return nil, err
	}
	if len(weights) == 0 || len(weights) != len(rates) || len(weights) != len(costs) {
		return nil, fmt.Errorf("symbol resonance: weight/rate/cost mismatch")
	}
	for key, weight := range weights {
		rate, ok1 := rates[key]
		cost, ok2 := costs[key]
		if !ok1 || !ok2 || weight < 0 || weight > 10000 || rate < 0 || rate > 10000 || cost < 1 {
			return nil, fmt.Errorf("symbol resonance: invalid rule for %v", key)
		}
		out.rules[key] = SymbolResonanceLevelRule{Weight: weight, SuccessRate: rate, Cost: uint32(cost)}
	}
	scalar := func(name string) (int64, error) {
		roots := ctpRoots(res, name)
		if len(roots) != 1 || len(roots[0].Cells) != 1 {
			return 0, fmt.Errorf("symbol resonance: expected scalar root %s", name)
		}
		return ctpInt(roots[0].Cells[0])
	}
	costItem, err := scalar("[cost item index]")
	if err != nil {
		return nil, err
	}
	multiCost, err := scalar("[multi color cost]")
	if err != nil {
		return nil, err
	}
	dupBonus, err := scalar("[duplicate button bonus rate]")
	if err != nil {
		return nil, err
	}
	multiRate, err := scalar("[multi color appearance rate]")
	if err != nil {
		return nil, err
	}
	failRoots := ctpRoots(res, "[fail reward]")
	if len(failRoots) != 1 || len(failRoots[0].Cells) != 2 {
		return nil, fmt.Errorf("symbol resonance: invalid fail reward")
	}
	failItem, err := ctpInt(failRoots[0].Cells[0])
	if err != nil {
		return nil, err
	}
	failCount, err := ctpInt(failRoots[0].Cells[1])
	if err != nil {
		return nil, err
	}
	if costItem <= 0 || costItem > math.MaxUint32 || multiCost <= 0 || multiCost > math.MaxUint32 ||
		dupBonus < 0 || dupBonus > math.MaxInt32 || multiRate < 0 || multiRate > 10000 ||
		failItem <= 0 || failItem > math.MaxUint32 || failCount <= 0 || failCount > math.MaxUint32 {
		return nil, fmt.Errorf("symbol resonance: invalid scalar parameters")
	}
	out.CostItemID = uint32(costItem)
	out.MultiColorCost = uint32(multiCost)
	out.DuplicateBonusRate = int(dupBonus)
	out.MultiColorRate = int(multiRate)
	out.FailReward = SymbolResonanceFailReward{Item: uint32(failItem), Count: uint32(failCount)}

	comboRoots := ctpRoots(res, "[resonance combo rate]")
	if len(comboRoots) != 1 {
		return nil, fmt.Errorf("symbol resonance: missing combo root")
	}
	comboOpts, err := ctpChildren(res, comboRoots[0], "[option]")
	if err != nil {
		return nil, err
	}
	type comboRow struct{ step, rate int }
	var combos []comboRow
	for _, opt := range comboOpts {
		step, err := ctpOneInt(res, opt, "[step]")
		if err != nil {
			return nil, err
		}
		rate, err := ctpOneInt(res, opt, "[rate]")
		if err != nil {
			return nil, err
		}
		combos = append(combos, comboRow{int(step), int(rate)})
	}
	sort.Slice(combos, func(i, j int) bool { return combos[i].step < combos[j].step })
	if len(combos) == 0 {
		return nil, fmt.Errorf("symbol resonance: empty combo table")
	}
	for i, row := range combos {
		if row.step != i+1 || row.rate < 0 || row.rate > 10000 {
			return nil, fmt.Errorf("symbol resonance: invalid combo rate table")
		}
		out.ComboRates = append(out.ComboRates, row.rate)
	}

	grouped := map[byte][]SymbolResonanceStep{}
	for _, root := range ctpRoots(sym, "[symbol option]") {
		typ, err := ctpOneInt(sym, root, "[type]")
		if err != nil {
			return nil, err
		}
		grade, err := ctpOneInt(sym, root, "[grade]")
		if err != nil {
			return nil, err
		}
		startFame, err := ctpOneInt(sym, root, "[start fame]")
		if err != nil {
			return nil, err
		}
		if typ < 0 || typ >= 5 || grade < 0 || grade > 255 || startFame < 0 || startFame > math.MaxUint32 {
			return nil, fmt.Errorf("symbol resonance: invalid symbol option header")
		}
		statRow, err := ctpOnly(sym, root, "[level stat]")
		if err != nil {
			return nil, err
		}
		vals, err := ctpCellsInts(statRow.Cells)
		if err != nil {
			return nil, err
		}
		if len(vals) == 0 || len(vals)%3 != 0 {
			return nil, fmt.Errorf("symbol resonance: invalid symbol level stat table")
		}
		cum := uint32(startFame)
		for i := 0; i < len(vals); i += 3 {
			level, statID, addFame := vals[i], vals[i+1], vals[i+2]
			if level < 1 || level > 255 || statID < 1 || addFame < 0 || addFame > math.MaxUint32 {
				return nil, fmt.Errorf("symbol resonance: invalid symbol level stat")
			}
			cum += uint32(addFame)
			grouped[byte(typ)] = append(grouped[byte(typ)], SymbolResonanceStep{Type: byte(typ), Grade: byte(grade), Level: byte(level), Fame: cum})
		}
	}
	if len(grouped) != 5 {
		return nil, fmt.Errorf("symbol resonance: missing symbol option types")
	}
	for typ := byte(0); typ < 5; typ++ {
		steps := grouped[typ]
		sort.Slice(steps, func(i, j int) bool {
			if steps[i].Grade != steps[j].Grade {
				return steps[i].Grade < steps[j].Grade
			}
			return steps[i].Level < steps[j].Level
		})
		if len(steps) < 2 {
			return nil, fmt.Errorf("symbol resonance: incomplete ladder for type %d", typ)
		}
		seen := map[[2]byte]bool{}
		for _, st := range steps {
			key := [2]byte{st.Grade, st.Level}
			if seen[key] {
				return nil, fmt.Errorf("symbol resonance: duplicate step")
			}
			seen[key] = true
		}
		for i := 0; i < len(steps)-1; i++ {
			if _, ok := out.rules[[2]byte{steps[i].Grade, steps[i].Level}]; !ok {
				return nil, fmt.Errorf("symbol resonance: missing rule for step %v", steps[i])
			}
		}
		out.stepsByType[typ] = steps
	}
	return out, nil
}

func (c *SymbolResonance567Catalog) DefaultSymbols() []byte {
	symbols := make([]byte, 15)
	for typ := byte(0); typ < 5; typ++ {
		first := c.stepsByType[typ][0]
		off := int(typ) * 3
		symbols[off] = typ
		symbols[off+1] = first.Grade
		symbols[off+2] = first.Level
	}
	return symbols
}

func (c *SymbolResonance567Catalog) ResolveSlot(symbols []byte, typ byte) (SymbolResonanceStep, error) {
	if len(symbols) != 15 || typ >= 5 {
		return SymbolResonanceStep{}, fmt.Errorf("symbol resonance: invalid state vector")
	}
	off := int(typ) * 3
	if symbols[off] != typ {
		return SymbolResonanceStep{}, fmt.Errorf("symbol resonance: symbol header mismatch")
	}
	g, l := symbols[off+1], symbols[off+2]
	for _, st := range c.stepsByType[typ] {
		if st.Grade == g && st.Level == l {
			return st, nil
		}
	}
	return SymbolResonanceStep{}, fmt.Errorf("symbol resonance: unknown step type=%d grade=%d level=%d", typ, g, l)
}

func (c *SymbolResonance567Catalog) IsMax(symbols []byte, typ byte) bool {
	cur, err := c.ResolveSlot(symbols, typ)
	if err != nil {
		return false
	}
	steps := c.stepsByType[typ]
	return cur == steps[len(steps)-1]
}

func (c *SymbolResonance567Catalog) AllBaseMaxed(symbols []byte) bool {
	for typ := byte(0); typ < 4; typ++ {
		if !c.IsMax(symbols, typ) {
			return false
		}
	}
	return true
}

func (c *SymbolResonance567Catalog) RuleForBase(symbols []byte, typ byte) (SymbolResonanceLevelRule, error) {
	if typ >= 4 {
		return SymbolResonanceLevelRule{}, fmt.Errorf("symbol resonance: base rule requires type 0..3")
	}
	cur, err := c.ResolveSlot(symbols, typ)
	if err != nil {
		return SymbolResonanceLevelRule{}, err
	}
	rule, ok := c.rules[[2]byte{cur.Grade, cur.Level}]
	if !ok {
		return SymbolResonanceLevelRule{}, fmt.Errorf("symbol resonance: symbol type %d is maxed", typ)
	}
	return rule, nil
}

func (c *SymbolResonance567Catalog) RuleForMultiColor(symbols []byte) (SymbolResonanceLevelRule, error) {
	var highest *SymbolResonanceStep
	for typ := byte(0); typ < 4; typ++ {
		if c.IsMax(symbols, typ) {
			continue
		}
		step, err := c.ResolveSlot(symbols, typ)
		if err != nil {
			return SymbolResonanceLevelRule{}, err
		}
		if highest == nil || step.Grade > highest.Grade || step.Grade == highest.Grade && step.Level > highest.Level {
			s := step
			highest = &s
		}
	}
	if highest == nil {
		return SymbolResonanceLevelRule{}, fmt.Errorf("symbol resonance: all base symbols maxed")
	}
	rule, ok := c.rules[[2]byte{highest.Grade, highest.Level}]
	if !ok {
		return SymbolResonanceLevelRule{}, fmt.Errorf("symbol resonance: missing multi color rule")
	}
	return rule, nil
}

func (c *SymbolResonance567Catalog) AdvanceBaseOneStep(symbols []byte, typ byte) error {
	if typ >= 4 {
		return fmt.Errorf("symbol resonance: can only advance base types")
	}
	cur, err := c.ResolveSlot(symbols, typ)
	if err != nil {
		return err
	}
	steps := c.stepsByType[typ]
	idx := -1
	for i, st := range steps {
		if st == cur {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("symbol resonance: step not found")
	}
	if idx+1 < len(steps) {
		next := steps[idx+1]
		symbols[int(typ)*3+1] = next.Grade
		symbols[int(typ)*3+2] = next.Level
	}
	return nil
}

func (c *SymbolResonance567Catalog) SyncMultiColor(symbols []byte) ([]byte, error) {
	min, err := c.ResolveSlot(symbols, 0)
	if err != nil {
		return nil, err
	}
	for typ := byte(1); typ < 4; typ++ {
		cand, err := c.ResolveSlot(symbols, typ)
		if err != nil {
			return nil, err
		}
		if cand.Grade < min.Grade || cand.Grade == min.Grade && cand.Level < min.Level {
			min = cand
		}
	}
	symbols[12] = 4
	symbols[13] = min.Grade
	symbols[14] = min.Level
	if _, err := c.ResolveSlot(symbols, 4); err != nil {
		return nil, err
	}
	return symbols, nil
}

// TotalFame sums the cumulative fame of the five symbol slots.
func (c *SymbolResonance567Catalog) TotalFame(symbols []byte) (uint32, error) {
	var total uint64
	for typ := byte(0); typ < 5; typ++ {
		st, err := c.ResolveSlot(symbols, typ)
		if err != nil {
			return 0, err
		}
		total += uint64(st.Fame)
	}
	if total > math.MaxUint32 {
		return math.MaxUint32, nil
	}
	return uint32(total), nil
}
