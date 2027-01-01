package catalog

import (
	"fmt"
	"sort"
	"strings"

	"dnflocal/internal/pvf"
)

// ---------------------------------------------------------------------------
// 云上长安 / 未央幻境 目录 (对照 C# PvfWeiyangCatalog / PvfWeiyangOddCatalog /
// PvfWeiyangCompoundCostCatalog / PvfWeiyangFusionCatalog / PvfWeiyangSealingCatalog)
// ---------------------------------------------------------------------------

const weiyangRoot = "etc/gcontents/200618_miangdevilpalace/"

const (
	// WeiyangOddScript / WeiyangCompassScript / WeiyangCompoundScript /
	// WeiyangSealingScript 是云上长安四张规则表在 PVF 里的相对路径。
	WeiyangOddScript      = weiyangRoot + "odddata.etc"
	WeiyangCompassScript  = weiyangRoot + "compassdata.etc"
	WeiyangCompoundScript = weiyangRoot + "miangdevilpalacecompounddata.etc"
	WeiyangSealingScript  = weiyangRoot + "miangdevilpalacesealingdata.etc"
)

// WeiyangColor 是辟邪玉的插槽颜色(Mount): real 为实玉,其余为虚玉的三种颜色。
type WeiyangColor uint8

const (
	WeiyangMountReal WeiyangColor = iota
	WeiyangMountRed
	WeiyangMountBlue
	WeiyangMountGreen
)

// WeiyangMountOf 解析 PVF 里的颜色名,对照 PvfWeiyangOddCatalog.Mounting。
func WeiyangMountOf(name string) (WeiyangColor, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "[real]":
		return WeiyangMountReal, true
	case "[virtual_red]":
		return WeiyangMountRed, true
	case "[virtual_blue]":
		return WeiyangMountBlue, true
	case "[virtual_green]":
		return WeiyangMountGreen, true
	}
	return 0, false
}

// WeiyangOddRule 是 odddata.etc 的一行词条规则(对应 PvfWeiyangOddCatalog.Rule)。
type WeiyangOddRule struct {
	ID           byte
	Name         string
	Color        WeiyangColor
	Minimum      int
	Maximum      int
	MinimumPower int
	MaximumPower int
	EffectScale  int
}

// WeiyangRoute 是司南楼层表里一条 (司南物品 -> 副本) 的映射。
type WeiyangRoute struct {
	Item    uint32
	Dungeon uint32
}

// WeiyangFloor 是 compassdata.etc 的一层信息。
type WeiyangFloor struct {
	Number        int
	OptionCount   int
	AltarCount    int
	RequiredPower int
	Routes        []WeiyangRoute
}

// WeiyangCost 是合成/封印报价里的一项(物品 0 表示金币)。
type WeiyangCost struct {
	Item  uint32
	Count int
}

// 合成消耗模式(C# PvfWeiyangCompoundCostCatalog.CostMode)。
const (
	WeiyangCostOnlyMaterial     = 0
	WeiyangCostMaterialsAndGold = 1
)

// WeiyangCompoundKey 是合成消耗表的键:(实玉/虚玉, 品质, 模式)。
type WeiyangCompoundKey struct {
	Real     bool
	Rarity   string
	CostMode int
}

// WeiyangOption 是 212 字节辟邪玉状态里的单条词条(偏移 128+i 编号,132+i 数值)。
type WeiyangOption struct {
	ID    byte
	Value int
}

// WeiyangCatalog 汇总云上长安全部规则表。
type WeiyangCatalog struct {
	GradeDivisions int
	HpPerPower     int
	Real           map[byte]WeiyangOddRule
	Virtual        map[byte]WeiyangOddRule

	Floors map[int]WeiyangFloor
	Routes map[uint32]WeiyangRoute

	Compound        map[WeiyangCompoundKey][]WeiyangCost
	FusionMaterials []uint32
	TradeWeights    []int
	// SingleAdditionalOptions / PartyAdditionalOptions 是融合时允许追加的词条编号。
	SingleAdditionalOptions []byte
	PartyAdditionalOptions  []byte

	SealingGrades     map[bool]map[int]WeiyangCost
	SealingExceptions map[bool]map[byte]WeiyangCost
	SealingMaterial   map[bool]uint32

	OutcomesReal    []WeiyangOutcome
	OutcomesVirtual []WeiyangOutcome
	Rates           map[WeiyangRateKey][]int
}

// WeiyangOutcome 是一条合成/封印输出候选(对照 PvfWeiyangCompoundOutcomeCatalog.Odd)。
type WeiyangOutcome struct {
	Item    uint32
	Trade   string
	Options int
	Mounts  []WeiyangColor
}

// WeiyangRateKey 是概率表的键(real、kind="trade"|"rarity"、排序后的两个键)。
type WeiyangRateKey struct {
	Real bool
	Kind string
	A    string
	B    string
}

// WeiyangOptionByName 是 C# Cn115WeiyangOptionCodes.ByName 的运行期常量副本。
// 名称取自 PVF odddata.etc 的选项文本,编号 1..134 与客户端档位一致。
var WeiyangOptionByName = map[string]byte{
	"all add absolute damage amplify": 1, "dark add absolute damage amplify": 2, "light add absolute damage amplify": 3, "fire add absolute damage amplify": 4,
	"water add absolute damage amplify": 5, "skill attack bonus amplify": 6, "increase critical damage amplify": 7, "increase damage amplify": 8,
	"all attack bonus amplify": 9, "physical_magical attack amplify": 10, "equipment attack amplify": 11, "all elemental attack amplify": 12,
	"buffer buff status": 13, "buffer buff status rate": 14, "buffer buff equipment damage": 15, "buffer buff equipment damage rate": 16,
	"buffer awaken status": 17, "buffer awaken status rate": 18, "hp max": 19, "mp max": 20,
	"physical defence": 21, "magical defence": 22, "physical critical": 23, "magical critical": 24,
	"dark element defence": 25, "light element defence": 26, "fire element defence": 27, "water element defence": 28,
	"speed": 29, "avoid": 30, "stuck": 31, "jump": 32,
	"hp regen": 33, "mp regen": 34, "dark element": 35, "light element": 36,
	"fire element": 37, "water element": 38, "10_15 skill level up": 39, "20_25 skill level up": 40,
	"30_35 skill level up": 41, "40_45 skill level up": 42, "55_60 skill level up": 43, "65_70 skill level up": 44,
	"75_80 skill level up": 45, "awaken skill 1 level skill up": 46, "awaken skill 2 level skill up": 47, "awaken skill 3 level skill up": 48,
	"inventory max weight": 49, "add damage by bleeding": 50, "add damage by blind": 51, "add damage by burn": 52,
	"add damage by confuse": 53, "add damage by curse": 54, "add damage by freeze": 55, "add damage by hold": 56,
	"add damage by lightning": 57, "add damage by poison": 58, "add damage by sleep": 59, "add damage by slow": 60,
	"add damage by stone": 61, "add damage by stun": 62, "add bleeding": 63, "add blind": 64,
	"add burn": 65, "add confuse": 66, "add curse": 67, "add freeze": 68,
	"add hold": 69, "add lightning": 70, "add poison": 71, "add sleep": 72,
	"add slow": 73, "add stone": 74, "add stun": 75, "add bleeding resist": 76,
	"add blind resist": 77, "add burn resist": 78, "add confuse resist": 79, "add curse resist": 80,
	"add freeze resist": 81, "add hold resist": 82, "add lightning resist": 83, "add poison resist": 84,
	"add sleep resist": 85, "add slow resist": 86, "add stone resist": 87, "add stun resist": 88,
	"add critical resist": 89, "decrease bleeding": 90, "decrease blind": 91, "decrease burn": 92,
	"decrease confuse": 93, "decrease curse": 94, "decrease freeze": 95, "decrease hold": 96,
	"decrease lightning": 97, "decrease poison": 98, "decrease sleep": 99, "decrease slow": 100,
	"decrease stone": 101, "decrease stun": 102, "decrease fire resist": 103, "decrease water resist": 104,
	"decrease light resist": 105, "decrease dark resist": 106, "decrease physical damage reduce": 107, "decrease magical damage reduce": 108,
	"add damage by counter": 109, "super armor": 110, "hold immune": 111, "add damage by beast": 112,
	"add damage by devil": 113, "add damage by human": 114, "add damage by organic": 115, "add damage by spirit": 116,
	"add damage by undead": 117, "add damage by back attack": 118, "aura add all attack bonus rate": 119, "aura physical defence": 120,
	"aura magical defence": 121, "add damage by oddpower": 122, "dochel power": 123, "dool power": 124,
	"gunggi power": 125, "hondon power": 126, "dual hpmax physicaldefence": 127, "dual hpmax magicaldefence": 128,
	"skill attack bonus": 129, "increase critical damage": 130, "increase damage": 131, "all attack bonus": 132,
	"physical_magical attack": 133, "equipment attack": 134,
}

// WeiyangOptionNameByID 是 WeiyangOptionByName 的反查表。
var WeiyangOptionNameByID = func() map[byte]string {
	out := make(map[byte]string, len(WeiyangOptionByName))
	for n, id := range WeiyangOptionByName {
		out[id] = n
	}
	return out
}()

// ---------------------------------------------------------------------------
// token helpers
// ---------------------------------------------------------------------------

// wyTag 只是把 [label] / [/label] 解析成小写名字。
func wyTag(t pvf.Token) (name string, closing bool, ok bool) {
	if t.Type != 3 {
		return "", false, false
	}
	s := strings.TrimSpace(t.Text)
	if len(s) < 2 || s[0] != '[' || s[len(s)-1] != ']' {
		return "", false, false
	}
	inner := strings.ToLower(strings.TrimSpace(s[1 : len(s)-1]))
	if strings.HasPrefix(inner, "/") {
		return strings.TrimSpace(inner[1:]), true, true
	}
	return inner, false, true
}

type wyCursor struct {
	toks []pvf.Token
	i    int
}

func (c *wyCursor) more() bool { return c.i < len(c.toks) }
func (c *wyCursor) next() pvf.Token {
	t := c.toks[c.i]
	c.i++
	return t
}
func (c *wyCursor) peek() pvf.Token { return c.toks[c.i] }
func (c *wyCursor) peekTag() (string, bool, bool) {
	if c.i >= len(c.toks) {
		return "", false, false
	}
	return wyTag(c.toks[c.i])
}

// nextInt 读取下一个整型 marker。
func (c *wyCursor) nextInt() (int, error) {
	if !c.more() || c.peek().Type != 0 {
		return 0, fmt.Errorf("weiyang: expected integer token")
	}
	return int(c.next().Value), nil
}

// nextText 读取下一个字符串 token。
func (c *wyCursor) nextText() (string, error) {
	if !c.more() || c.peek().Type != 3 && c.peek().Type != 6 {
		return "", fmt.Errorf("weiyang: expected text token")
	}
	return c.next().Text, nil
}

// ---------------------------------------------------------------------------
// import
// ---------------------------------------------------------------------------

// ImportWeiyangCatalog 解析 PVF 中云上长安的四张规则表。
func ImportWeiyangCatalog(a *pvf.Archive) (*WeiyangCatalog, error) {
	if a == nil {
		return nil, fmt.Errorf("weiyang catalog requires a script source")
	}
	c := &WeiyangCatalog{
		Real:              map[byte]WeiyangOddRule{},
		Virtual:           map[byte]WeiyangOddRule{},
		Floors:            map[int]WeiyangFloor{},
		Routes:            map[uint32]WeiyangRoute{},
		Compound:          map[WeiyangCompoundKey][]WeiyangCost{},
		SealingGrades:     map[bool]map[int]WeiyangCost{},
		SealingExceptions: map[bool]map[byte]WeiyangCost{},
		SealingMaterial:   map[bool]uint32{},
		Rates:             map[WeiyangRateKey][]int{},
	}
	odd, err := a.Tokens(WeiyangOddScript)
	if err != nil {
		return nil, err
	}
	if err = parseWeiyangOddData(odd, c); err != nil {
		return nil, err
	}
	comp, err := a.Tokens(WeiyangCompassScript)
	if err != nil {
		return nil, err
	}
	if err = parseWeiyangCompassData(comp, c); err != nil {
		return nil, err
	}
	compound, err := a.Tokens(WeiyangCompoundScript)
	if err != nil {
		return nil, err
	}
	if err = parseWeiyangCompoundData(compound, c); err != nil {
		return nil, err
	}
	sealing, err := a.Tokens(WeiyangSealingScript)
	if err != nil {
		return nil, err
	}
	if err = parseWeiyangSealingData(sealing, c); err != nil {
		return nil, err
	}
	if len(c.Real) == 0 || len(c.Virtual) == 0 || len(c.Floors) == 0 || len(c.Compound) == 0 {
		return nil, fmt.Errorf("weiyang: incomplete retained PVF catalog")
	}
	return c, nil
}

func parseWeiyangOddData(toks []pvf.Token, out *WeiyangCatalog) error {
	for i := 0; i < len(toks); i++ {
		l, closing, ok := wyTag(toks[i])
		if !ok || closing {
			continue
		}
		switch l {
		case "odd power separation":
			if i+1 < len(toks) && toks[i+1].Type == 0 {
				out.GradeDivisions = int(toks[i+1].Value)
				i++
			}
		case "increase hp per odd power":
			if i+1 < len(toks) && toks[i+1].Type == 0 {
				out.HpPerPower = int(toks[i+1].Value)
				i++
			}
		case "real odd data", "virtual odd data":
			real := l == "real odd data"
			var body []pvf.Token
			j := i + 1
			for ; j < len(toks); j++ {
				if l2, closing2, ok2 := wyTag(toks[j]); ok2 && closing2 && l2 == l {
					break
				}
				body = append(body, toks[j])
			}
			rules, err := parseWeiyangOddTable(body, real)
			if err != nil {
				return err
			}
			if real {
				out.Real = rules
			} else {
				out.Virtual = rules
			}
			i = j
		}
	}
	return nil
}

func parseWeiyangOddTable(body []pvf.Token, real bool) (map[byte]WeiyangOddRule, error) {
	if len(body) == 0 || len(body)%10 != 0 {
		return nil, fmt.Errorf("weiyang: incomplete odd table (%d tokens)", len(body))
	}
	out := make(map[byte]WeiyangOddRule, len(body)/10)
	for i := 0; i < len(body); i += 10 {
		name := strings.TrimSpace(body[i].Text)
		id, ok := WeiyangOptionByName[name]
		if !ok {
			id, ok = WeiyangOptionByName[strings.ToLower(name)]
		}
		if !ok {
			return nil, fmt.Errorf("weiyang: unverified option name %q", name)
		}
		color, ok := WeiyangMountOf(body[i+1].Text)
		if !ok {
			return nil, fmt.Errorf("weiyang: unknown option color %q", body[i+1].Text)
		}
		rule := WeiyangOddRule{
			ID:           id,
			Name:         name,
			Color:        color,
			Minimum:      int(body[i+2].Value),
			Maximum:      int(body[i+3].Value),
			MinimumPower: int(body[i+4].Value),
			MaximumPower: int(body[i+5].Value),
			EffectScale:  int(body[i+6].Value),
		}
		if _, dup := out[id]; dup {
			return nil, fmt.Errorf("weiyang: duplicate odd option %d", id)
		}
		out[id] = rule
	}
	return out, nil
}

func parseWeiyangCompassData(toks []pvf.Token, out *WeiyangCatalog) error {
	i := 0
	for i < len(toks) {
		l, closing, ok := wyTag(toks[i])
		if !ok || closing || l != "floor" {
			i++
			continue
		}
		i++
		if i >= len(toks) || toks[i].Type != 0 {
			return fmt.Errorf("weiyang: missing compass floor number")
		}
		floor := WeiyangFloor{Number: int(toks[i].Value)}
		i++
		for i < len(toks) {
			l2, closing2, ok2 := wyTag(toks[i])
			if !ok2 {
				i++
				continue
			}
			if closing2 {
				i++
				break
			}
			if l2 == "floor" {
				break
			}
			switch l2 {
			case "option count", "alter count", "odd power require":
				i++
				if i >= len(toks) || toks[i].Type != 0 {
					return fmt.Errorf("weiyang: missing compass floor field %q", l2)
				}
				v := int(toks[i].Value)
				switch l2 {
				case "option count":
					floor.OptionCount = v
				case "alter count":
					floor.AltarCount = v
				default:
					floor.RequiredPower = v
				}
				i++
			case "upgrade info":
				i++
				var rows []pvf.Token
				for i < len(toks) {
					if _, _, isLabel := wyTag(toks[i]); isLabel || toks[i].Type == 3 {
						break
					}
					rows = append(rows, toks[i])
					i++
				}
				if len(rows) < 4 {
					return fmt.Errorf("weiyang: incomplete compass route table")
				}
				rest := rows[4:]
				for k := 0; k+6 < len(rest); k += 7 {
					if rest[k].Type != 0 || rest[k+1].Type != 0 {
						return fmt.Errorf("weiyang: invalid compass route row")
					}
					floor.Routes = append(floor.Routes, WeiyangRoute{
						Item:    uint32(rest[k].Value),
						Dungeon: uint32(rest[k+1].Value),
					})
				}
			default:
				i++
			}
		}
		if floor.Number <= 0 || floor.OptionCount < 0 || floor.AltarCount < 0 || floor.RequiredPower < 0 {
			return fmt.Errorf("weiyang: invalid compass floor %d", floor.Number)
		}
		if _, dup := out.Floors[floor.Number]; dup {
			return fmt.Errorf("weiyang: repeated compass floor %d", floor.Number)
		}
		out.Floors[floor.Number] = floor
		for _, r := range floor.Routes {
			if _, dup := out.Routes[r.Item]; !dup {
				out.Routes[r.Item] = r
			}
		}
	}
	return nil
}

func parseWeiyangCompoundData(toks []pvf.Token, out *WeiyangCatalog) error {
	c := &wyCursor{toks: toks}
	for c.more() {
		l, closing, ok := c.peekTag()
		if !ok || closing {
			c.next()
			continue
		}
		c.next()
		switch l {
		case "compound cost info":
			if err := parseWeiyangCompoundCosts(c, out); err != nil {
				return err
			}
		case "compass trade type fusion":
			if err := parseWeiyangTradeFusion(c, out); err != nil {
				return err
			}
		case "compass real odd fusion info":
			if err := parseWeiyangOddFusion(c, out); err != nil {
				return err
			}
		case "odd real compound rate info":
			if err := parseWeiyangOutcomeSection(c, out, "odd real compound rate info", true); err != nil {
				return err
			}
		case "odd virtual compound rate info":
			if err := parseWeiyangOutcomeSection(c, out, "odd virtual compound rate info", false); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseWeiyangCompoundCosts(c *wyCursor, out *WeiyangCatalog) error {
	for c.more() {
		l, closing, ok := c.peekTag()
		if ok && closing && l == "compound cost info" {
			c.next()
			return nil
		}
		if !ok || closing || l != "cost info" {
			c.next()
			continue
		}
		c.next()
		real := true
		rarity := ""
		for c.more() {
			l2, closing2, ok2 := c.peekTag()
			if ok2 && closing2 {
				c.next()
				if l2 == "cost info" {
					break
				}
				continue
			}
			if !ok2 || closing2 {
				c.next()
				continue
			}
			switch l2 {
			case "odd type":
				c.next()
				kind, err := c.nextText()
				if err != nil {
					return err
				}
				switch strings.ToLower(strings.TrimSpace(kind)) {
				case "odd real":
					real = true
				case "odd virtual":
					real = false
				default:
					return fmt.Errorf("weiyang: unknown odd kind %q", kind)
				}
			case "rarity":
				c.next()
				text, err := c.nextText()
				if err != nil {
					return err
				}
				rarity = strings.ToLower(strings.TrimSpace(text))
				switch rarity {
				case "rare", "unique", "legendary", "epic":
				default:
					return fmt.Errorf("weiyang: unknown rarity %q", text)
				}
			case "only material", "materials":
				c.next()
				mode := WeiyangCostOnlyMaterial
				if l2 == "materials" {
					mode = WeiyangCostMaterialsAndGold
				}
				var costs []WeiyangCost
				for c.more() {
					_, closing3, ok3 := c.peekTag()
					if ok3 && closing3 {
						c.next()
						break
					}
					if ok3 {
						break
					}
					if c.peek().Type != 0 {
						c.next()
						continue
					}
					item := uint32(c.next().Value)
					if !c.more() || c.peek().Type != 0 {
						return fmt.Errorf("weiyang: expected cost count")
					}
					count := int(c.next().Value)
					if count < 0 {
						return fmt.Errorf("weiyang: negative cost")
					}
					costs = append(costs, WeiyangCost{Item: item, Count: count})
				}
				if len(costs) == 0 {
					return fmt.Errorf("weiyang: empty cost list")
				}
				key := WeiyangCompoundKey{Real: real, Rarity: rarity, CostMode: mode}
				if _, dup := out.Compound[key]; dup {
					return fmt.Errorf("weiyang: repeated cost rule %+v", key)
				}
				out.Compound[key] = costs
			default:
				c.next()
			}
		}
	}
	return nil
}

func parseWeiyangTradeFusion(c *wyCursor, out *WeiyangCatalog) error {
	for c.more() {
		l, closing, ok := c.peekTag()
		if ok && closing && l == "compass trade type fusion" {
			c.next()
			return nil
		}
		if !ok || closing {
			c.next()
			continue
		}
		if l != "rate info" {
			c.next()
			continue
		}
		c.next()
		for c.more() {
			_, closing2, ok2 := c.peekTag()
			if ok2 && closing2 {
				c.next()
				break
			}
			if ok2 {
				break
			}
			if c.peek().Type != 0 {
				c.next()
				continue
			}
			out.TradeWeights = append(out.TradeWeights, int(c.next().Value))
		}
	}
	return nil
}

func parseWeiyangOddFusion(c *wyCursor, out *WeiyangCatalog) error {
	for c.more() {
		l, closing, ok := c.peekTag()
		if ok && closing && l == "compass real odd fusion info" {
			c.next()
			return nil
		}
		if !ok || closing {
			c.next()
			continue
		}
		switch l {
		case "fusion material index":
			c.next()
			out.FusionMaterials = nil
			for c.more() {
				_, closing2, ok2 := c.peekTag()
				if ok2 && closing2 {
					c.next()
					break
				}
				if ok2 {
					break
				}
				if c.peek().Type != 0 {
					c.next()
					continue
				}
				out.FusionMaterials = append(out.FusionMaterials, uint32(c.next().Value))
			}
		case "single additional option list", "party additional option list":
			c.next()
			var opts []byte
			for c.more() {
				_, closing2, ok2 := c.peekTag()
				if ok2 && closing2 {
					c.next()
					break
				}
				if ok2 {
					break
				}
				if c.peek().Type != 0 {
					c.next()
					continue
				}
				v := int(c.next().Value)
				if v < 1 || v > 255 {
					return fmt.Errorf("weiyang: invalid additional option %d", v)
				}
				opts = append(opts, byte(v))
			}
			if l == "single additional option list" {
				out.SingleAdditionalOptions = opts
			} else {
				out.PartyAdditionalOptions = opts
			}
		default:
			c.next()
		}
	}
	return nil
}

func parseWeiyangSealingData(toks []pvf.Token, out *WeiyangCatalog) error {
	c := &wyCursor{toks: toks}
	for c.more() {
		l, closing, ok := c.peekTag()
		if !ok || closing {
			c.next()
			continue
		}
		c.next()
		switch l {
		case "odd sealing exception cost info":
			if err := parseWeiyangSealingGroup(c, out, "odd sealing exception cost info", true); err != nil {
				return err
			}
		case "odd sealing cost info":
			if err := parseWeiyangSealingGroup(c, out, "odd sealing cost info", false); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseWeiyangSealingGroup(c *wyCursor, out *WeiyangCatalog, section string, exception bool) error {
	group := "cost by grade"
	if exception {
		group = "cost by option type"
	}
	for c.more() {
		l, closing, ok := c.peekTag()
		if ok && closing && l == section {
			c.next()
			return nil
		}
		if !ok || closing {
			c.next()
			continue
		}
		if l != group {
			c.next()
			continue
		}
		c.next()
		for c.more() {
			l2, closing2, ok2 := c.peekTag()
			if ok2 && closing2 {
				if l2 == group {
					c.next()
				}
				break
			}
			if ok2 {
				break
			}
			kind, err := c.nextText()
			if err != nil {
				return err
			}
			real := true
			switch strings.ToLower(strings.TrimSpace(kind)) {
			case "odd real":
				real = true
			case "odd virtual":
				real = false
			default:
				return fmt.Errorf("weiyang: invalid sealing odd kind %q", kind)
			}
			material, err := c.nextInt()
			if err != nil || material <= 0 {
				return fmt.Errorf("weiyang: missing sealing material")
			}
			if existing, ok := out.SealingMaterial[real]; ok && existing != uint32(material) {
				return fmt.Errorf("weiyang: inconsistent sealing material")
			}
			out.SealingMaterial[real] = uint32(material)
			for c.more() {
				l3, closing3, ok3 := c.peekTag()
				if ok3 && closing3 {
					if l3 == group {
						c.next()
					}
					break
				}
				if ok3 {
					break
				}
				if exception {
					name, err := c.nextText()
					if err != nil {
						return err
					}
					count, err := c.nextInt()
					if err != nil {
						return fmt.Errorf("weiyang: missing exception count")
					}
					id, ok := WeiyangOptionByName[name]
					if !ok {
						id, ok = WeiyangOptionByName[strings.ToLower(strings.TrimSpace(name))]
					}
					if !ok {
						return fmt.Errorf("weiyang: unknown exception option %q", name)
					}
					if count < 0 {
						return fmt.Errorf("weiyang: negative sealing cost")
					}
					if out.SealingExceptions[real] == nil {
						out.SealingExceptions[real] = map[byte]WeiyangCost{}
					}
					out.SealingExceptions[real][id] = WeiyangCost{Item: uint32(material), Count: count}
					continue
				}
				if c.peek().Type != 0 {
					c.next()
					continue
				}
				grade, err := c.nextInt()
				if err != nil {
					return err
				}
				count, err := c.nextInt()
				if err != nil {
					return fmt.Errorf("weiyang: missing grade count")
				}
				if grade < 1 || count < 0 {
					return fmt.Errorf("weiyang: invalid sealing grade row")
				}
				if out.SealingGrades[real] == nil {
					out.SealingGrades[real] = map[int]WeiyangCost{}
				}
				out.SealingGrades[real][grade] = WeiyangCost{Item: uint32(material), Count: count}
			}
		}
	}
	return nil
}

// parseWeiyangOutcomeSection 解析 [odd real/virtual compound rate info]:
// [rate info] 里的 [key] 概率向量与 [real/virtual odd list] 输出候选表。
func parseWeiyangOutcomeSection(c *wyCursor, out *WeiyangCatalog, section string, real bool) error {
	for c.more() {
		l, closing, ok := c.peekTag()
		if ok && closing && l == section {
			c.next()
			return nil
		}
		if !ok || closing {
			c.next()
			continue
		}
		switch l {
		case "rate info":
			c.next()
			if err := parseWeiyangRateInfo(c, out, real); err != nil {
				return err
			}
		case "real odd list", "virtual odd list":
			c.next()
			list, err := parseWeiyangOddList(c, real)
			if err != nil {
				return err
			}
			if real {
				out.OutcomesReal = list
			} else {
				out.OutcomesVirtual = list
			}
		default:
			c.next()
		}
	}
	return nil
}

func parseWeiyangRateInfo(c *wyCursor, out *WeiyangCatalog, real bool) error {
	kind := ""
	values := map[string]bool{
		"trade": true, "seal": true, "unseal": true,
	}
	rarities := map[string]bool{
		"rare": true, "unique": true, "legendary": true, "epic": true,
	}
	for c.more() {
		l, closing, ok := c.peekTag()
		if !ok {
			c.next()
			continue
		}
		if closing {
			c.next()
			if l == "rate info" {
				return nil
			}
			continue
		}
		switch l {
		case "rate info":
			c.next()
			return nil
		case "compound type":
			c.next()
			text, err := c.nextText()
			if err != nil {
				return err
			}
			kind = strings.ToLower(strings.TrimSpace(text))
			if kind != "trade" && kind != "rarity" {
				return fmt.Errorf("weiyang: unknown rate kind %q", kind)
			}
			if !real && kind != "trade" {
				return fmt.Errorf("weiyang: virtual rate kind must be trade")
			}
		case "key":
			c.next()
			a, err := c.nextText()
			if err != nil {
				return err
			}
			b, err := c.nextText()
			if err != nil {
				return err
			}
			a = strings.ToLower(strings.TrimSpace(a))
			b = strings.ToLower(strings.TrimSpace(b))
			if c.more() {
				if l2, _, _ := c.peekTag(); l2 != "result rate" {
					return fmt.Errorf("weiyang: missing result rate")
				}
				c.next()
			}
			var vector []int
			for c.more() {
				l3, closing3, ok3 := c.peekTag()
				if ok3 && closing3 && l3 == "result rate" {
					c.next()
					break
				}
				if ok3 {
					break
				}
				if c.peek().Type != 0 {
					c.next()
					continue
				}
				vector = append(vector, int(c.next().Value))
			}
			// 消耗 [/key] 闭合标签。
			for c.more() {
				l4, closing4, ok4 := c.peekTag()
				if ok4 && closing4 && l4 == "key" {
					c.next()
					break
				}
				if ok4 {
					break
				}
				c.next()
			}
			allowed := values
			if kind == "rarity" {
				allowed = rarities
			}
			want := 3
			if kind == "rarity" {
				want = 4
			}
			if !allowed[a] || !allowed[b] || len(vector) != want {
				return fmt.Errorf("weiyang: invalid result vector %q/%q", a, b)
			}
			if a > b {
				a, b = b, a
			}
			key := WeiyangRateKey{Real: real, Kind: kind, A: a, B: b}
			if _, dup := out.Rates[key]; dup {
				return fmt.Errorf("weiyang: duplicate rate vector %+v", key)
			}
			out.Rates[key] = vector
		default:
			c.next()
		}
	}
	return nil
}

func parseWeiyangOddList(c *wyCursor, real bool) ([]WeiyangOutcome, error) {
	label := "real odd list"
	if !real {
		label = "virtual odd list"
	}
	var out []WeiyangOutcome
	for c.more() {
		l, closing, ok := c.peekTag()
		if ok && closing {
			c.next()
			if l == label {
				break
			}
			continue
		}
		if ok || c.peek().Type != 0 {
			break
		}
		item := uint32(c.next().Value)
		trade, err := c.nextText()
		if err != nil {
			return nil, err
		}
		trade = strings.ToLower(strings.TrimSpace(trade))
		options, err := c.nextInt()
		if err != nil {
			return nil, err
		}
		switch trade {
		case "trade", "seal", "unseal":
		default:
			return nil, fmt.Errorf("weiyang: unknown outcome trade %q", trade)
		}
		outcome := WeiyangOutcome{Item: item, Trade: trade, Options: options}
		if real {
			outcome.Mounts = []WeiyangColor{WeiyangMountReal}
		} else {
			for c.more() {
				if c.peek().Type != 6 && c.peek().Type != 3 {
					break
				}
				color, ok := WeiyangMountOf(c.peek().Text)
				if !ok {
					break
				}
				c.next()
				outcome.Mounts = append(outcome.Mounts, color)
			}
			if len(outcome.Mounts) == 0 {
				return nil, fmt.Errorf("weiyang: virtual outcome %d has no mount", item)
			}
		}
		out = append(out, outcome)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("weiyang: empty outcome list for %s", label)
	}
	return out, nil
}

// Rate 查概率向量(自动按字典序归一化 A/B)。
func (c *WeiyangCatalog) Rate(real bool, kind, a, b string) ([]int, bool) {
	if c == nil {
		return nil, false
	}
	if a > b {
		a, b = b, a
	}
	v, ok := c.Rates[WeiyangRateKey{Real: real, Kind: kind, A: a, B: b}]
	return v, ok
}

// RealOutcome 按 trade 与词条数查实玉输出候选。
func (c *WeiyangCatalog) RealOutcome(trade string, options int) (WeiyangOutcome, bool) {
	if c == nil {
		return WeiyangOutcome{}, false
	}
	for _, o := range c.OutcomesReal {
		if o.Trade == trade && o.Options == options {
			return o, true
		}
	}
	return WeiyangOutcome{}, false
}

// VirtualOutcomes 返回某一 trade 下全部虚玉输出候选。
func (c *WeiyangCatalog) VirtualOutcomes(trade string) []WeiyangOutcome {
	if c == nil {
		return nil
	}
	var out []WeiyangOutcome
	for _, o := range c.OutcomesVirtual {
		if o.Trade == trade {
			out = append(out, o)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// queries
// ---------------------------------------------------------------------------

// IsWeiyangDungeonType 对照 PvfWeiyangCatalog.IsWeiyang:未央幻境三种副本类型。
func IsWeiyangDungeonType(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "miang devil palace", "miang devil palace damaged", "miang devil palace special":
		return true
	}
	return false
}

// OddRule 查实玉/虚玉词条规则。
func (c *WeiyangCatalog) OddRule(id byte, real bool) (WeiyangOddRule, bool) {
	if c == nil {
		return WeiyangOddRule{}, false
	}
	if real {
		r, ok := c.Real[id]
		return r, ok
	}
	r, ok := c.Virtual[id]
	return r, ok
}

// WeiyangOddPower 对照 PvfWeiyangOddCatalog.Power(rule, value)。
func WeiyangOddPower(rule WeiyangOddRule, value int) int {
	maxAbs := rule.Maximum
	maxPower := rule.MaximumPower
	if value <= 0 {
		maxAbs = -rule.Minimum
		if maxAbs < 0 {
			maxAbs = -maxAbs
		}
		maxPower = rule.MinimumPower
	}
	abs := value
	if abs < 0 {
		abs = -abs
	}
	if abs == 0 {
		return 1
	}
	if abs >= maxAbs {
		if maxPower == 0 {
			return 1
		}
		return maxPower
	}
	power := int(float32(maxPower) * float32(abs) / float32(maxAbs))
	if power == 0 {
		return 1
	}
	return power
}

// OddPower 计算一条 212 字节辟邪玉状态的虚玉力量总和(对照 PvfWeiyangOddCatalog.Power)。
func (c *WeiyangCatalog) OddPower(state []byte) int {
	if c == nil || len(state) != 212 {
		return 0
	}
	total := 0
	for i := 0; i < 4; i++ {
		id := state[128+i]
		if id == 0 {
			continue
		}
		rule, ok := c.Virtual[id]
		if !ok {
			continue
		}
		total += WeiyangOddPower(rule, int(state[132+i]))
	}
	return total
}

// WeiyangOddGrade 对照 PvfWeiyangOddCatalog.Grade(rule, value, divisions)。
func WeiyangOddGrade(rule WeiyangOddRule, value, divisions int) int {
	if divisions < 1 || divisions > 256 {
		return 0
	}
	result := 0
	lo := rule.Minimum
	step := 0
	if rule.Minimum < 0 {
		step = (rule.Maximum - rule.Minimum) / divisions
		if step <= 0 {
			return 0
		}
	}
	for i := 1; i <= divisions; i++ {
		var hi int
		if rule.Minimum < 0 {
			if lo > rule.Maximum {
				break
			}
			if lo == 0 {
				lo = 1
			}
			hi = lo + step - 1
		} else if rule.Minimum == rule.Maximum {
			lo = rule.Minimum
			hi = rule.Maximum
		} else {
			lo = (i-1)*rule.Maximum/divisions + rule.Minimum
			hi = i * rule.Maximum / divisions
		}
		if value >= lo && value <= hi {
			result = i
		}
		if rule.Minimum < 0 {
			lo += step
		}
	}
	return result
}

// OddGrade 按词条编号与数值求品阶。
func (c *WeiyangCatalog) OddGrade(id byte, value int, real bool) int {
	rule, ok := c.OddRule(id, real)
	if !ok {
		return 0
	}
	return WeiyangOddGrade(rule, value, c.GradeDivisions)
}

// CompoundQuote 对照 PvfWeiyangCompoundCostCatalog.Quote:把两份品质的消耗合并。
func (c *WeiyangCatalog) CompoundQuote(real bool, firstRarity, secondRarity string, mode int) ([]WeiyangCost, error) {
	if c == nil || mode < 0 || mode > WeiyangCostMaterialsAndGold {
		return nil, fmt.Errorf("weiyang: unknown cost mode %d", mode)
	}
	var merged []WeiyangCost
	add := func(list []WeiyangCost) {
		for _, cost := range list {
			found := false
			for i := range merged {
				if merged[i].Item == cost.Item {
					merged[i].Count += cost.Count
					found = true
					break
				}
			}
			if !found {
				merged = append(merged, cost)
			}
		}
	}
	for _, rarity := range []string{firstRarity, secondRarity} {
		costs, ok := c.Compound[WeiyangCompoundKey{Real: real, Rarity: rarity, CostMode: mode}]
		if !ok {
			return nil, fmt.Errorf("weiyang: unquoted input rarity %q", rarity)
		}
		add(costs)
	}
	return merged, nil
}

// SealingQuote 对照 PvfWeiyangSealingCatalog.Quote:按每条词条的品阶/例外累计封印材料。
func (c *WeiyangCatalog) SealingQuote(options []WeiyangOption, real bool) (WeiyangCost, error) {
	if c == nil {
		return WeiyangCost{}, fmt.Errorf("weiyang: missing catalog")
	}
	var quote WeiyangCost
	for _, opt := range options {
		if opt.ID == 0 {
			continue
		}
		if _, ok := c.OddRule(opt.ID, real); !ok {
			return WeiyangCost{}, fmt.Errorf("weiyang: unknown instance option %d", opt.ID)
		}
		cost, ok := c.SealingExceptions[real][opt.ID]
		if !ok {
			grade := c.OddGrade(opt.ID, opt.Value, real)
			cost, ok = c.SealingGrades[real][grade]
			if !ok {
				return WeiyangCost{}, fmt.Errorf("weiyang: unquoted instance value %d=%d", opt.ID, opt.Value)
			}
		}
		if quote.Item == 0 {
			quote.Item = cost.Item
		} else if quote.Item != cost.Item {
			return WeiyangCost{}, fmt.Errorf("weiyang: inconsistent sealing material")
		}
		quote.Count += cost.Count
	}
	if quote.Item == 0 {
		return WeiyangCost{}, fmt.Errorf("weiyang: empty instance has no sealing quote")
	}
	return quote, nil
}

// FloorsSorted 返回按层号升序的楼层列表(便于日志与测试)。
func (c *WeiyangCatalog) FloorsSorted() []WeiyangFloor {
	if c == nil {
		return nil
	}
	out := make([]WeiyangFloor, 0, len(c.Floors))
	for _, f := range c.Floors {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}
