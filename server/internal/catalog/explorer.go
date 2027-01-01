package catalog

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"dnflocal/internal/pvf"
)

// ExplorerCatalog 是 56.7.15 冒险团(Explorer Club)的系统配置。
//
// 数据来源与 C# 参考实现一致:
//
//	etc/adventurersystem/adventurersystem2018.etc
//
// 顶层 [max adventure level]/[adventure exp rate]/[adventure exp table] 给出
// 等级表;[shop]...[/shop] 给出每个商店的积分上限、每点经验规则与商品表。
// 账号总经验按角色经验合计,再按 exp rate 折算后逐级扣除 LevelCosts 得到
// 冒险团等级(见 Project)。
const explorerSystemPath = "etc/adventurersystem/adventurersystem2018.etc"

type ExplorerCatalog struct {
	Source     pvf.ArchiveSnapshot
	MaxLevel   int
	ExpRate    float64
	LevelCosts []uint64
	Shops      map[byte]ExplorerShop
	// Benefits 是 [attribute list] 给出的逐级账号加成,1..MaxLevel 必须齐全。
	// 结算经验加成(C# Cn115DungeonSettlement)与四维展示都读这张表。
	Benefits map[int]ExplorerLevelBenefit
}

type ExplorerShop struct {
	Index              byte
	Maximum            uint32
	ExperiencePerPoint uint32
	PointsPerStep      uint32
	ResetPoints        bool
	Offers             map[uint32]ExplorerOffer
}

type ExplorerOffer struct {
	Item  uint32
	Level int
	Price uint32
	Limit uint32
}

// ImportExplorerCatalog 从脚本缓存读取冒险团系统配置。
func ImportExplorerCatalog(a *pvf.Archive) (*ExplorerCatalog, error) {
	if a == nil {
		return nil, fmt.Errorf("explorer catalog requires a script source")
	}
	cells, err := a.Tokens(explorerSystemPath)
	if err != nil {
		return nil, err
	}
	c := &ExplorerCatalog{Source: a.Snapshot(), Shops: map[byte]ExplorerShop{}}
	sections := textSections(cells)
	maxValues, ok := explorerSectionValues(sections, "max adventure level")
	if !ok || len(maxValues) != 1 || maxValues[0].Type != 0 {
		return nil, fmt.Errorf("explorer: invalid [max adventure level]")
	}
	c.MaxLevel = int(maxValues[0].Value)
	if c.MaxLevel < 1 || c.MaxLevel > 65535 {
		return nil, fmt.Errorf("explorer: max adventure level %d out of range", c.MaxLevel)
	}
	rateValues, ok := explorerSectionValues(sections, "adventure exp rate")
	if !ok || len(rateValues) != 1 || rateValues[0].Type != 2 {
		return nil, fmt.Errorf("explorer: invalid [adventure exp rate]")
	}
	c.ExpRate = float64(rateValues[0].Number)
	if c.ExpRate <= 0 || math.IsNaN(c.ExpRate) || math.IsInf(c.ExpRate, 0) {
		return nil, fmt.Errorf("explorer: invalid exp rate %v", c.ExpRate)
	}
	tableValues, ok := explorerSectionValues(sections, "adventure exp table")
	if !ok || len(tableValues)%2 != 0 || len(tableValues)/2 < c.MaxLevel {
		return nil, fmt.Errorf("explorer: incomplete adventure exp table")
	}
	for i := 0; i < len(tableValues); i += 2 {
		row := i / 2
		if tableValues[i].Type != 0 || int(tableValues[i].Value) != row+1 {
			return nil, fmt.Errorf("explorer: invalid level in exp table row %d", row)
		}
		if tableValues[i+1].Type != 6 {
			return nil, fmt.Errorf("explorer: exp table row %d cost is not text", row)
		}
		cost, parseErr := strconv.ParseUint(strings.TrimSpace(tableValues[i+1].Text), 10, 64)
		if parseErr != nil {
			return nil, fmt.Errorf("explorer: exp table row %d cost: %w", row, parseErr)
		}
		if row == 0 {
			if cost != 0 {
				return nil, fmt.Errorf("explorer: level 1 cost must be 0")
			}
		} else if cost <= c.LevelCosts[row-1] {
			return nil, fmt.Errorf("explorer: exp table row %d is not increasing", row)
		}
		c.LevelCosts = append(c.LevelCosts, cost)
	}

	shops, err := textBlocks(cells, "shop")
	if err != nil {
		return nil, err
	}
	if len(shops) == 0 {
		return nil, fmt.Errorf("explorer: no shop blocks")
	}
	for _, block := range shops {
		shop, err := parseExplorerShop(block, c.MaxLevel)
		if err != nil {
			return nil, err
		}
		if _, exists := c.Shops[shop.Index]; exists {
			return nil, fmt.Errorf("explorer: duplicate shop %d", shop.Index)
		}
		c.Shops[shop.Index] = shop
	}
	// C# PvfExplorerClubCatalog 在 Shops 之后构造 Benefits,福利表缺失或不完整
	// 会让整个目录加载失败,因此这里同样作为硬错误而不是降级为空表。
	benefits, err := parseExplorerBenefits(cells, c.MaxLevel)
	if err != nil {
		return nil, err
	}
	c.Benefits = benefits
	return c, nil
}

func parseExplorerShop(block []pvf.Token, maxLevel int) (ExplorerShop, error) {
	var shop ExplorerShop
	sections := textSections(block)
	index, err := explorerSectionScalar(sections, "index")
	if err != nil {
		return shop, err
	}
	if index < 0 || index > 4 {
		return shop, fmt.Errorf("explorer: shop index %d out of range", index)
	}
	maximum, err := explorerSectionScalar(sections, "max shop point")
	if err != nil {
		return shop, err
	}
	if maximum < 0 {
		return shop, fmt.Errorf("explorer: shop %d negative maximum", index)
	}
	shop = ExplorerShop{Index: byte(index), Maximum: uint32(maximum), Offers: map[uint32]ExplorerOffer{}}
	if values, ok := explorerSectionValues(sections, "exp to get shop point"); ok {
		if len(values) != 2 || values[0].Type != 0 || values[1].Type != 0 || values[0].Value <= 0 || values[1].Value <= 0 {
			return shop, fmt.Errorf("explorer: shop %d invalid exp to get shop point", index)
		}
		shop.ExperiencePerPoint = uint32(values[0].Value)
		shop.PointsPerStep = uint32(values[1].Value)
	}
	for _, s := range sections {
		if s.name == "reset point" {
			shop.ResetPoints = true
		}
	}
	offerValues, ok := explorerSectionValues(sections, "adventurer shop purchase info")
	if !ok || len(offerValues)%5 != 0 {
		return shop, fmt.Errorf("explorer: shop %d incomplete purchase info", index)
	}
	for i := 0; i < len(offerValues); i += 5 {
		var n [5]int
		for k := 0; k < 5; k++ {
			if offerValues[i+k].Type != 0 {
				return shop, fmt.Errorf("explorer: shop %d offer is not integer list", index)
			}
			n[k] = int(offerValues[i+k].Value)
		}
		item, level, price, limit, reset := n[0], n[1], n[2], n[3], n[4]
		if item <= 0 || level < 1 || level > maxLevel || price < 0 || limit < 1 || reset != 3 {
			return shop, fmt.Errorf("explorer: shop %d invalid offer %v", index, n)
		}
		if _, dup := shop.Offers[uint32(item)]; dup {
			return shop, fmt.Errorf("explorer: shop %d duplicate offer %d", index, item)
		}
		shop.Offers[uint32(item)] = ExplorerOffer{Item: uint32(item), Level: level, Price: uint32(price), Limit: uint32(limit)}
	}
	return shop, nil
}

func explorerSectionValues(sections []struct {
	name   string
	values []pvf.Token
}, name string) ([]pvf.Token, bool) {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, s := range sections {
		if s.name == want {
			return s.values, true
		}
	}
	return nil, false
}

func explorerSectionScalar(sections []struct {
	name   string
	values []pvf.Token
}, name string) (int, error) {
	values, ok := explorerSectionValues(sections, name)
	if !ok || len(values) != 1 || values[0].Type != 0 {
		return 0, fmt.Errorf("explorer: invalid [%s]", name)
	}
	return int(values[0].Value), nil
}

// Project 把账号累计角色经验折算成冒险团等级与当前级内进度。
func (c *ExplorerCatalog) Project(characterExperience int64) (uint32, uint64) {
	if characterExperience < 0 {
		characterExperience = 0
	}
	remaining := uint64(math.Trunc(float64(characterExperience) * c.ExpRate))
	level := 1
	for level < c.MaxLevel && level < len(c.LevelCosts) && remaining >= c.LevelCosts[level] {
		remaining -= c.LevelCosts[level]
		level++
	}
	if level == c.MaxLevel {
		remaining = 0
	}
	return uint32(level), remaining
}

// RequiredCharacterExperience 返回达到指定冒险团等级所需的账号角色经验。
func (c *ExplorerCatalog) RequiredCharacterExperience(level int) uint64 {
	if level < 1 || level > c.MaxLevel {
		return math.MaxUint64
	}
	var total uint64
	for i := 1; i < level && i < len(c.LevelCosts); i++ {
		total += c.LevelCosts[i]
	}
	return uint64(math.Ceil(float64(total) / c.ExpRate))
}

// ExplorerCollection 对应 contents/2023/adventurecollection/etc/adventurecollection.cos,
// 即 56.7.15 冒险团里的"冒险图鉴":两本书(0=怪物卡片,1=装备)。
const explorerCollectionPath = "contents/2023/adventurecollection/etc/adventurecollection.cos"

type ExplorerCollection struct {
	Source      pvf.ArchiveSnapshot
	ConsumeItem bool
	Books       [2]*ExplorerCollectionBook
}

type ExplorerCollectionBook struct {
	Groups      []ExplorerCollectionGroup
	Conversions map[uint32]uint32
}

func (b *ExplorerCollectionBook) Resolve(item uint32) (uint32, bool) {
	if b == nil || item == 0 {
		return 0, false
	}
	for _, g := range b.Groups {
		if g.NoConversion && containsUint32(g.Items, item) {
			return item, true
		}
	}
	canonical := item
	if converted, ok := b.Conversions[item]; ok {
		canonical = converted
	}
	for _, g := range b.Groups {
		if containsUint32(g.Items, canonical) {
			return canonical, true
		}
	}
	return 0, false
}

func (b *ExplorerCollectionBook) Group(id uint32) (ExplorerCollectionGroup, bool) {
	if b == nil {
		return ExplorerCollectionGroup{}, false
	}
	for _, g := range b.Groups {
		if g.Id == id {
			return g, true
		}
	}
	return ExplorerCollectionGroup{}, false
}

type ExplorerCollectionGroup struct {
	Id           uint32
	Items        []uint32
	Required     int
	Rewards      []ExplorerCollectionReward
	NoConversion bool
	Compressed   bool
}

type ExplorerCollectionReward struct {
	Type  int
	Id    uint32
	Count uint32
}

func containsUint32(list []uint32, v uint32) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ImportExplorerCollection 解析冒险图鉴脚本。结构比旧版 catalog.AdventureCollection
// 多了奖励表与强制转换表,协议与 C# 参考实现一致。
func ImportExplorerCollection(a *pvf.Archive) (*ExplorerCollection, error) {
	if a == nil {
		return nil, fmt.Errorf("explorer collection requires a script source")
	}
	cells, err := a.Tokens(explorerCollectionPath)
	if err != nil {
		return nil, err
	}
	out := &ExplorerCollection{Source: a.Snapshot()}
	sections := textSections(cells)
	consume, err := explorerSectionScalar(sections, "delete material item")
	if err != nil || consume < 0 || consume > 1 {
		return nil, fmt.Errorf("explorer collection: invalid [delete material item]")
	}
	out.ConsumeItem = consume == 1
	for book, name := range []string{"monster card collection", "equip item collection"} {
		block, err := textSingleBlock(cells, name)
		if err != nil {
			return nil, fmt.Errorf("explorer collection: %w", err)
		}
		parsed, err := parseExplorerBook(block)
		if err != nil {
			return nil, fmt.Errorf("explorer collection book %d: %w", book, err)
		}
		out.Books[book] = parsed
	}
	return out, nil
}

func parseExplorerBook(block []pvf.Token) (*ExplorerCollectionBook, error) {
	book := &ExplorerCollectionBook{Conversions: map[uint32]uint32{}}
	groups, err := textBlocks(block, "group")
	if err != nil {
		return nil, err
	}
	seen := map[uint32]bool{}
	for _, groupTokens := range groups {
		g, err := parseExplorerGroup(groupTokens)
		if err != nil {
			return nil, err
		}
		if seen[g.Id] {
			return nil, fmt.Errorf("duplicate group %d", g.Id)
		}
		seen[g.Id] = true
		book.Groups = append(book.Groups, g)
	}
	convertBlock, err := textSingleBlock(block, "forced convert table")
	if err != nil {
		return nil, err
	}
	ints, err := textBlockInts(convertBlock)
	if err != nil {
		return nil, fmt.Errorf("forced convert table: %w", err)
	}
	if len(ints)%2 != 0 {
		return nil, fmt.Errorf("forced convert table has odd length")
	}
	for i := 0; i < len(ints); i += 2 {
		from, to := ints[i], ints[i+1]
		if from <= 0 || to <= 0 {
			return nil, fmt.Errorf("invalid conversion pair")
		}
		inGroup := false
		for _, g := range book.Groups {
			if containsUint32(g.Items, uint32(to)) {
				inGroup = true
				break
			}
		}
		if !inGroup {
			return nil, fmt.Errorf("conversion target %d not in any group", to)
		}
		if _, dup := book.Conversions[uint32(from)]; dup {
			return nil, fmt.Errorf("duplicate conversion source %d", from)
		}
		book.Conversions[uint32(from)] = uint32(to)
	}
	return book, nil
}

func parseExplorerGroup(tokens []pvf.Token) (ExplorerCollectionGroup, error) {
	var g ExplorerCollectionGroup
	sections := textSections(tokens)
	index, err := explorerSectionScalar(sections, "index")
	if err != nil || index < 0 {
		return g, fmt.Errorf("invalid group index")
	}
	g.Id = uint32(index)
	required, err := explorerSectionScalar(sections, "need registered item index count")
	if err != nil || required <= 0 {
		return g, fmt.Errorf("group %d invalid required count", index)
	}
	g.Required = required
	itemValues, ok := explorerSectionValues(sections, "need item index")
	if !ok || len(itemValues) == 0 || required > len(itemValues) {
		return g, fmt.Errorf("group %d invalid [need item index]", index)
	}
	seen := map[uint32]bool{}
	for _, t := range itemValues {
		if t.Type != 0 || t.Value <= 0 {
			return g, fmt.Errorf("group %d invalid item entry", index)
		}
		item := uint32(t.Value)
		if seen[item] {
			return g, fmt.Errorf("group %d duplicate item %d", index, item)
		}
		seen[item] = true
		g.Items = append(g.Items, item)
	}
	for _, s := range sections {
		switch s.name {
		case "not convert item index":
			g.NoConversion = true
		case "need item compression":
			g.Compressed = true
		}
	}
	rewardValues, _ := explorerSectionValues(sections, "rewards")
	for i := 0; i < len(rewardValues); {
		if rewardValues[i].Type != 0 {
			return g, fmt.Errorf("group %d reward type is not integer", index)
		}
		typ := int(rewardValues[i].Value)
		i++
		var size int
		switch typ {
		case 0, 1:
			size = 2
		case 2:
			size = 1
		default:
			return g, fmt.Errorf("group %d unknown reward type %d", index, typ)
		}
		if i+size > len(rewardValues) {
			return g, fmt.Errorf("group %d truncated reward", index)
		}
		if rewardValues[i].Type != 0 {
			return g, fmt.Errorf("group %d reward id is not integer", index)
		}
		id := int(rewardValues[i].Value)
		i++
		var count int
		if size == 2 {
			if rewardValues[i].Type != 0 {
				return g, fmt.Errorf("group %d reward count is not integer", index)
			}
			count = int(rewardValues[i].Value)
			i++
		} else {
			count = 1
		}
		if id < 0 || count < 0 || (typ == 0 && (id == 0 || count == 0)) {
			return g, fmt.Errorf("group %d invalid reward", index)
		}
		g.Rewards = append(g.Rewards, ExplorerCollectionReward{Type: typ, Id: uint32(id), Count: uint32(count)})
	}
	return g, nil
}
