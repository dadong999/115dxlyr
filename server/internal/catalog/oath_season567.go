package catalog

import (
	"fmt"
	"strings"

	"dnflocal/internal/pvf"
)

// OathSeason567 is independent of the active slot-49 item and its big node.
type OathSeason567 struct {
	minimum         byte
	upper           []uint32
	itemXP          map[[2]int32]uint32
	maxAcquisitions uint32
	oathEquipment   []uint32
	rewards         []OathSeasonReward
	penaltyRanges   []OathPenaltyRange567
	dungeons        map[uint32]OathDungeonCategory567
	raidAreas       map[uint32]OathDungeonCategory567
	csDungeons      map[uint32]OathDungeonCategory567
	csRaidAreas     map[uint32]OathDungeonCategory567
}

type OathPenaltyBand567 struct {
	MinFame, MaxFame, Ratio uint32
}

type OathPenaltyRule567 struct {
	Number       uint32
	DefaultRatio uint32
	Bands        []OathPenaltyBand567
}

type OathPenaltyRange567 struct {
	MinLevel, MaxLevel uint32
	Rules              map[uint32]OathPenaltyRule567
}

// OathDungeonCategory567 对应 contents/system/seasonlevel/main.cos 的
// [dungeon category] 条目:普通副本/高级副本/军团/攻坚战在惩罚规则下按
// 难度给出的每周迷雾誓约经验基数。
type OathDungeonCategory567 struct {
	Type              string
	DefaultExperience map[byte]uint32
	ScalarExperience  uint32
	PenaltyRule       uint32
	CsOnly            bool
}

func (c OathDungeonCategory567) ExperienceFor(difficulty byte) uint32 {
	if v, ok := c.DefaultExperience[difficulty]; ok {
		return v
	}
	return c.ScalarExperience
}

// CategorySourceType 返回 2798 每周行的 source_type 枚举(1..6),与 C#
// PvfSeasonLevelCatalog.CategorySourceType 一致。
func (s OathSeason567) CategorySourceType(kind string) uint32 {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "normal dungeon":
		return 1
	case "higher dungeon":
		return 2
	case "legion":
		return 3
	case "raid":
		return 4
	case "oath":
		return 5
	case "etc":
		return 6
	default:
		return 0
	}
}

func (s OathSeason567) FindDungeon(dungeon uint32) (OathDungeonCategory567, bool) {
	c, ok := s.dungeons[dungeon]
	return c, ok
}

func (s OathSeason567) FindRaidArea(area uint32) (OathDungeonCategory567, bool) {
	c, ok := s.raidAreas[area]
	return c, ok
}

// FindExpItemCategory 按 C# FindExpItemCategory:优先 cs only 虚拟条目,找不到
// 再回退正式表。
func (s OathSeason567) FindExpItemCategory(sourceID uint32, isRaidArea bool) (OathDungeonCategory567, bool) {
	if isRaidArea {
		if c, ok := s.csRaidAreas[sourceID]; ok {
			return c, true
		}
		c, ok := s.raidAreas[sourceID]
		return c, ok
	}
	if c, ok := s.csDungeons[sourceID]; ok {
		return c, true
	}
	c, ok := s.dungeons[sourceID]
	return c, ok
}

// PenaltyRatio 按角色等级与名望计算每周经验惩罚比例(百分比)。
func (s OathSeason567) PenaltyRatio(characterLevel, fame, ruleSet uint32) uint32 {
	if ruleSet == 0 {
		return 100
	}
	for _, r := range s.penaltyRanges {
		if characterLevel < r.MinLevel || characterLevel > r.MaxLevel {
			continue
		}
		rule, ok := r.Rules[ruleSet]
		if !ok {
			return 100
		}
		for _, b := range rule.Bands {
			if fame >= b.MinFame && fame <= b.MaxFame {
				return b.Ratio
			}
		}
		return rule.DefaultRatio
	}
	return 100
}

type OathSeasonReward struct {
	Stage   uint32
	BitMask uint32
	Item    uint32
	Count   uint32
}

func (s OathSeason567) InitialLevel(characterLevel byte) uint32 {
	return s.Level(characterLevel, 0)
}

func (s OathSeason567) Level(characterLevel byte, xp uint32) uint32 {
	if characterLevel < s.minimum || len(s.upper) == 0 {
		return 0
	}
	return s.SeasonLevel(xp)
}

// SeasonLevel 只按赛季经验折算等级,不检查角色等级(对应 C# catalog.Level)。
func (s OathSeason567) SeasonLevel(xp uint32) uint32 {
	for i, limit := range s.upper {
		if xp <= limit {
			return uint32(i + 1)
		}
	}
	return uint32(len(s.upper))
}

func (s OathSeason567) MinimumLevel() byte { return s.minimum }

func (s OathSeason567) MaxLevel() uint32 { return uint32(len(s.upper)) }

func (s OathSeason567) MaxOathAcquisitions() uint32 { return s.maxAcquisitions }

func (s OathSeason567) OathEquipment() []uint32 { return append([]uint32(nil), s.oathEquipment...) }

// AcquisitionCount 由赛季等级换算可获取太初誓约的次数:最高级前
// maxAcquisitions 级内每升一级给一次,封顶 maxAcquisitions。
func (s OathSeason567) AcquisitionCount(xp uint32) uint32 {
	if s.maxAcquisitions == 0 || len(s.upper) == 0 {
		return 0
	}
	level := s.SeasonLevel(xp)
	maxLevel := uint32(len(s.upper))
	start := uint32(0)
	if maxLevel > s.maxAcquisitions {
		start = maxLevel - s.maxAcquisitions
	}
	if level <= start {
		return 0
	}
	n := level - start
	if n > s.maxAcquisitions {
		n = s.maxAcquisitions
	}
	return n
}

func (s OathSeason567) LevelReward(stage uint32) (OathSeasonReward, bool) {
	for _, r := range s.rewards {
		if r.Stage == stage {
			return r, true
		}
	}
	return OathSeasonReward{}, false
}

func (s OathSeason567) MaximumXP() uint32 {
	if len(s.upper) == 0 {
		return 0
	}
	return s.upper[len(s.upper)-1]
}

// ItemExperience follows the item's source and difficulty, never a client value.
// Only unrestricted town items without a weekly penalty can use this route.
func (s OathSeason567) ItemExperience(it Item, level byte) (source, xp uint32) {
	if !it.Stackable || it.Kind != "[etc]" || s.InitialLevel(level) == 0 || int32(level) < it.MinimumLevel {
		return 0, 0
	}
	c := it.Source.Cells
	job, place, action := section(c, "[usable job]"), section(c, "[action usable place]"), section(c, "[action type]")
	if len(job) != 1 || job[0].Text != "[all]" || len(place) != 2 || place[0].Text != "[seria room]" || place[1].Text != "[village]" ||
		len(action) != 4 || action[0].Text != "[season level system exp]" || action[1].Type != 0 || action[1].Value != 5 || action[2].Type != 0 || action[3].Type != 0 {
		return 0, 0
	}
	return uint32(action[2].Value), s.itemXP[[2]int32{action[2].Value, action[3].Value}]
}

func LoadOathSeason567(a *pvf.Archive) (OathSeason567, error) {
	if a == nil {
		return OathSeason567{}, fmt.Errorf("missing CN oath season scripts")
	}
	cells, err := a.Tokens("contents/system/seasonlevel/main.cos")
	if err != nil {
		return OathSeason567{}, err
	}
	return parseOathSeason567(cells)
}

func parseOathSeason567(cells []pvf.Token) (OathSeason567, error) {
	var out OathSeason567
	id, _, valid := ordinarySingleInt(cells, "[season id]")
	minimum, _, minOK := ordinarySingleInt(cells, "[require minimum level]")
	if !valid || id != 1 || !minOK || minimum != 115 {
		return out, fmt.Errorf("unsupported CN oath season %d at character level %d", id, minimum)
	}
	chart, err := textSingleBlock(cells, "exp level chart")
	if err != nil {
		return out, err
	}
	rows, err := textBlocks(chart, "level")
	if err != nil || len(rows) == 0 {
		return out, fmt.Errorf("missing oath season level chart")
	}
	// Each [acc exp] is an inclusive upper bound. The first band starts at
	// zero accumulated XP; no dungeon completion or claim is implied.
	out.minimum = byte(minimum)
	for i, row := range rows {
		upper, hasUpper, ok := ordinarySingleInt(row, "[acc exp]")
		if len(row) < 2 || row[0].Type != 0 || row[0].Value != int32(i+1) || row[1].Type != 3 || !ok || !hasUpper || upper < 0 || i > 0 && uint32(upper) <= out.upper[i-1] {
			return OathSeason567{}, fmt.Errorf("invalid oath season level %d", i+1)
		}
		out.upper = append(out.upper, uint32(upper))
	}
	maxAcq, _, maxAcqOK := ordinarySingleInt(cells, "[max oath acquisition count]")
	if !maxAcqOK || maxAcq <= 0 || maxAcq > int64(len(out.upper)) {
		return OathSeason567{}, fmt.Errorf("invalid oath season max acquisition count")
	}
	out.maxAcquisitions = uint32(maxAcq)
	equipBlock, err := textSingleBlock(cells, "oath equipment list")
	if err != nil {
		return OathSeason567{}, err
	}
	equipInts, err := textBlockInts(equipBlock)
	if err != nil || len(equipInts) == 0 {
		return OathSeason567{}, fmt.Errorf("invalid oath equipment list")
	}
	for _, v := range equipInts {
		if v <= 0 {
			return OathSeason567{}, fmt.Errorf("invalid oath equipment template %d", v)
		}
		out.oathEquipment = append(out.oathEquipment, uint32(v))
	}
	rewardBlock, err := textSingleBlock(cells, "mist oath level reward")
	if err != nil {
		return OathSeason567{}, err
	}
	rewardRows, err := textBlocks(rewardBlock, "level")
	if err != nil || len(rewardRows) == 0 {
		return OathSeason567{}, fmt.Errorf("missing oath level rewards")
	}
	for _, row := range rewardRows {
		stage := int32(0)
		if len(row) > 0 && row[0].Type == 0 {
			stage = row[0].Value
		}
		maskToks, rewardToks := section(row, "[bit mask]"), section(row, "[reward]")
		if stage <= 0 || len(maskToks) != 1 || maskToks[0].Type != 0 || maskToks[0].Value <= 0 || len(rewardToks) != 2 || rewardToks[0].Type != 0 || rewardToks[1].Type != 0 || rewardToks[0].Value <= 0 || rewardToks[1].Value <= 0 {
			return OathSeason567{}, fmt.Errorf("invalid oath level reward row")
		}
		mask := uint32(maskToks[0].Value)
		for _, prev := range out.rewards {
			if prev.Stage == uint32(stage) || prev.BitMask&mask != 0 {
				return OathSeason567{}, fmt.Errorf("duplicate oath level reward")
			}
		}
		out.rewards = append(out.rewards, OathSeasonReward{Stage: uint32(stage), BitMask: mask, Item: uint32(rewardToks[0].Value), Count: uint32(rewardToks[1].Value)})
	}
	ranges, err := parseOathPenaltyRanges567(cells)
	if err != nil {
		return OathSeason567{}, err
	}
	out.penaltyRanges = ranges
	out.dungeons = map[uint32]OathDungeonCategory567{}
	out.raidAreas = map[uint32]OathDungeonCategory567{}
	out.csDungeons = map[uint32]OathDungeonCategory567{}
	out.csRaidAreas = map[uint32]OathDungeonCategory567{}
	categories, err := textBlocks(cells, "dungeon category")
	if err != nil {
		return OathSeason567{}, err
	}
	out.itemXP = make(map[[2]int32]uint32)
	for _, cat := range categories {
		if err := parseOathCategory567(cat, &out); err != nil {
			return OathSeason567{}, err
		}
		kind, idx, exp := section(cat, "[type]"), section(cat, "[dungeon index]"), section(cat, "[default exp]")
		penalty, present, ok := ordinarySingleInt(cat, "[enable penalty rule set]")
		if len(kind) != 1 || kind[0].Text != "etc" || !present || !ok || penalty != 0 || len(idx) != 2 || idx[0].Type != 0 || idx[0].Value <= 0 ||
			len(exp) < 3 || len(exp)%2 != 1 || exp[0].Type != 0 || exp[0].Value != -1 {
			continue
		}
		for i := 1; i < len(exp); i += 2 {
			key := [2]int32{idx[0].Value, exp[i].Value}
			if exp[i].Type != 0 || exp[i].Value < 0 || exp[i].Value > 255 || exp[i+1].Type != 0 || exp[i+1].Value <= 0 || out.itemXP[key] != 0 {
				return OathSeason567{}, fmt.Errorf("invalid oath item experience row %v", key)
			}
			out.itemXP[key] = uint32(exp[i+1].Value)
		}
	}
	return out, nil
}

func parseOathPenaltyRanges567(cells []pvf.Token) ([]OathPenaltyRange567, error) {
	// 顶层 [penalty rule set] ... [/penalty rule set] 才是惩罚规则表;脚本末尾
	// 还有若干同名的无闭合引用标签,不能要求全文只有一个同名块。
	start, end := -1, -1
	for i, t := range cells {
		label, closing, ok := textLabel(t)
		if !ok || closing || label != "penalty rule set" {
			continue
		}
		start = i
		depth := 1
		for j := i + 1; j < len(cells); j++ {
			l2, c2, ok2 := textLabel(cells[j])
			if !ok2 || l2 != "penalty rule set" {
				continue
			}
			if c2 {
				depth--
				if depth == 0 {
					end = j
					break
				}
			} else {
				depth++
			}
		}
		break
	}
	if start < 0 || end < 0 {
		return nil, fmt.Errorf("unclosed [penalty rule set]")
	}
	rows, err := textBlocks(cells[start+1:end], "level")
	if err != nil || len(rows) == 0 {
		return nil, fmt.Errorf("missing oath penalty rule set levels")
	}
	var out []OathPenaltyRange567
	for _, row := range rows {
		if len(row) < 2 || row[0].Type != 0 || row[1].Type != 0 || row[0].Value < 0 || row[1].Value < row[0].Value {
			return nil, fmt.Errorf("invalid oath penalty level range")
		}
		r := OathPenaltyRange567{MinLevel: uint32(row[0].Value), MaxLevel: uint32(row[1].Value), Rules: map[uint32]OathPenaltyRule567{}}
		rules, err := textBlocks(row[2:], "rule")
		if err != nil || len(rules) == 0 {
			return nil, fmt.Errorf("missing oath penalty rules")
		}
		for _, rb := range rules {
			rule := OathPenaltyRule567{}
			if noToks := section(rb, "[no]"); len(noToks) == 1 && noToks[0].Type == 0 && noToks[0].Value > 0 {
				rule.Number = uint32(noToks[0].Value)
			} else {
				return nil, fmt.Errorf("invalid oath penalty rule number")
			}
			if defToks := section(rb, "[default exp ratio]"); len(defToks) == 1 && defToks[0].Type == 0 && defToks[0].Value >= 0 {
				rule.DefaultRatio = uint32(defToks[0].Value)
			} else {
				return nil, fmt.Errorf("invalid oath penalty default ratio")
			}
			bandToks := section(rb, "[exp ratio]")
			if len(bandToks)%3 != 0 {
				return nil, fmt.Errorf("invalid oath penalty band")
			}
			for i := 0; i < len(bandToks); i += 3 {
				if bandToks[i].Type != 0 || bandToks[i+1].Type != 0 || bandToks[i+2].Type != 0 || bandToks[i].Value < 0 || bandToks[i+1].Value < bandToks[i].Value || bandToks[i+2].Value < 0 {
					return nil, fmt.Errorf("invalid oath penalty band values")
				}
				rule.Bands = append(rule.Bands, OathPenaltyBand567{MinFame: uint32(bandToks[i].Value), MaxFame: uint32(bandToks[i+1].Value), Ratio: uint32(bandToks[i+2].Value)})
			}
			if _, dup := r.Rules[rule.Number]; dup {
				return nil, fmt.Errorf("duplicate oath penalty rule %d", rule.Number)
			}
			r.Rules[rule.Number] = rule
		}
		out = append(out, r)
	}
	return out, nil
}

func oathIntTokens(tokens []pvf.Token) []int32 {
	var out []int32
	for _, t := range tokens {
		if t.Type == 0 {
			out = append(out, t.Value)
		}
	}
	return out
}

func parseOathCategory567(cat []pvf.Token, out *OathSeason567) error {
	kindToks := section(cat, "[type]")
	if len(kindToks) != 1 || strings.TrimSpace(kindToks[0].Text) == "" {
		return fmt.Errorf("invalid oath dungeon category type")
	}
	kind := strings.ToLower(strings.TrimSpace(kindToks[0].Text))
	if out.CategorySourceType(kind) == 0 {
		return fmt.Errorf("unknown oath dungeon category %q", kind)
	}
	category := OathDungeonCategory567{Type: kind, DefaultExperience: map[byte]uint32{}}
	expTokens := section(cat, "[default exp]")
	expInts := oathIntTokens(expTokens)
	switch {
	case len(expInts) == 1 && expInts[0] != -1:
		if expInts[0] > 0 {
			category.ScalarExperience = uint32(expInts[0])
		}
	case len(expInts) >= 2 && expInts[0] == -1 && len(expInts)%2 == 1:
		for i := 1; i+1 < len(expInts); i += 2 {
			diff := expInts[i]
			if diff < 0 || diff > 255 {
				return fmt.Errorf("invalid oath dungeon difficulty %d", diff)
			}
			value := expInts[i+1]
			if value < 0 {
				value = 0
			}
			category.DefaultExperience[byte(diff)] = uint32(value)
		}
	default:
		return fmt.Errorf("invalid oath dungeon default exp")
	}
	if penToks := section(cat, "[enable penalty rule set]"); len(penToks) > 0 {
		if len(penToks) != 1 || penToks[0].Type != 0 || penToks[0].Value < 0 {
			return fmt.Errorf("invalid oath dungeon penalty rule")
		}
		category.PenaltyRule = uint32(penToks[0].Value)
	}
	for _, t := range cat {
		if t.Type == 3 && strings.EqualFold(strings.TrimSpace(t.Text), "[cs only]") {
			category.CsOnly = true
			break
		}
	}
	var dungeons, raidAreas []uint32
	for _, v := range oathIntTokens(section(cat, "[dungeon index]")) {
		if v > 0 {
			dungeons = append(dungeons, uint32(v))
		}
	}
	for _, v := range oathIntTokens(section(cat, "[raid area]")) {
		if v > 0 {
			raidAreas = append(raidAreas, uint32(v))
		}
	}
	usesRaidArea := kind == "legion" || kind == "raid"
	if category.CsOnly {
		if usesRaidArea {
			for _, a := range raidAreas {
				out.csRaidAreas[a] = category
			}
		} else {
			for _, d := range dungeons {
				out.csDungeons[d] = category
			}
		}
		return nil
	}
	if usesRaidArea {
		for _, a := range raidAreas {
			if _, dup := out.raidAreas[a]; dup {
				return fmt.Errorf("duplicate oath raid area %d", a)
			}
			out.raidAreas[a] = category
		}
	} else {
		for _, d := range dungeons {
			if _, dup := out.dungeons[d]; dup {
				return fmt.Errorf("duplicate oath dungeon %d", d)
			}
			out.dungeons[d] = category
		}
	}
	return nil
}
