package catalog

import (
	"fmt"
	"strings"

	"dnflocal/internal/pvf"
)

// ExplorerCatalog extends the same 56.7.15 table used for wallet and
// roster levels. Keeping its rational projection avoids rounding into a
// different benefit tier at exact experience thresholds.
type ExplorerCatalog struct {
	ExplorerWalletCatalog
	Benefits map[int]ExplorerLevelBenefit
}

func ImportExplorerCatalog(a *pvf.Archive) (*ExplorerCatalog, error) {
	wallet, err := ImportExplorerWallet(a)
	if err != nil {
		return nil, err
	}
	cells, err := a.Tokens("etc/adventurersystem/adventurersystem2018.etc")
	if err != nil {
		return nil, err
	}
	benefits, err := parseExplorerBenefits(cells, int(wallet.MaximumLevel))
	if err != nil {
		return nil, err
	}
	return &ExplorerCatalog{ExplorerWalletCatalog: *wallet, Benefits: benefits}, nil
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
