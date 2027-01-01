package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"

	"golang.org/x/text/encoding/simplifiedchinese"
	_ "modernc.org/sqlite"
)

// explorerClub 把 56.7.15 冒险团所需的目录、图鉴表与物品索引聚合在一起。
// 协议与业务规则对照 C# 参考实现 Cn115ExplorerClub。
type explorerClub struct {
	catalog    *catalog.ExplorerCatalog
	collection *catalog.ExplorerCollection
	itemsDB    *sql.DB
	gameplay   *catalog.Gameplay
}

func loadExplorerClub(a *pvf.Archive, adventureCatalogPath, source string, gameplay *catalog.Gameplay) (*explorerClub, error) {
	if a == nil {
		return nil, fmt.Errorf("explorer club requires the staged script cache")
	}
	cat, err := catalog.ImportExplorerCatalog(a)
	if err != nil {
		return nil, err
	}
	col, err := catalog.ImportExplorerCollection(a)
	if err != nil {
		return nil, err
	}
	if cat.Source.Checksum != source || col.Source.Checksum != source {
		return nil, fmt.Errorf("explorer club source mismatch")
	}
	e := &explorerClub{catalog: cat, collection: col, gameplay: gameplay}
	itemsPath := filepath.Join(filepath.Dir(adventureCatalogPath), "items.db")
	if info, statErr := os.Stat(itemsPath); statErr == nil && info.Size() > 0 {
		abs, absErr := filepath.Abs(itemsPath)
		if absErr == nil {
			dsn := "file:" + filepath.ToSlash(abs) + "?mode=ro&immutable=1"
			if db, openErr := sql.Open("sqlite", dsn); openErr == nil {
				e.itemsDB = db
			}
		}
	}
	return e, nil
}

func (e *explorerClub) Close() {
	if e != nil && e.itemsDB != nil {
		_ = e.itemsDB.Close()
		e.itemsDB = nil
	}
}

func (e *explorerClub) shopRules() []characters.ExplorerShopRule {
	keys := make([]int, 0, len(e.catalog.Shops))
	for k := range e.catalog.Shops {
		keys = append(keys, int(k))
	}
	sort.Ints(keys)
	rules := make([]characters.ExplorerShopRule, 0, len(keys))
	for _, k := range keys {
		s := e.catalog.Shops[byte(k)]
		rules = append(rules, characters.ExplorerShopRule{
			Shop: s.Index, Maximum: s.Maximum, ExperiencePerPoint: s.ExperiencePerPoint,
			PointsPerStep: s.PointsPerStep, ResetPoints: s.ResetPoints,
		})
	}
	return rules
}

func explorerCreatedDate(role characters.Role, now time.Time) uint32 {
	t := now
	if role.CreatedAt != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, role.CreatedAt); err == nil {
			t = parsed
		} else if parsed, err = time.Parse(time.RFC3339, role.CreatedAt); err == nil {
			t = parsed
		}
	}
	cst := t.UTC().In(time.FixedZone("CST", 8*3600))
	return uint32(cst.Year()*10000 + int(cst.Month())*100 + cst.Day())
}

// Overview 组装 mode 0/1 的冒险团概览。账号级状态由 store 维护。
// server/channel 来自当前连接的频道身份,对照 C# Cn115ExplorerClub.QueryCore
// 传入的 connection.Cn115ServerNo / connection.Cn115ChannelNo。
func (e *explorerClub) Overview(ctx context.Context, store *characters.Store, role characters.Role, roles []characters.Role, q gamewire.ExplorerQuery, now time.Time, server byte, channel uint32) ([]byte, error) {
	state, err := store.ExplorerState(ctx, e.shopRules(), characters.ExplorerPeriod(now))
	if err != nil {
		return nil, err
	}
	level, exp := e.catalog.Project(int64(state.Experience))
	count := len(roles)
	if count > 0xffff {
		count = 0xffff
	}
	return gamewire.ExplorerOverview(q, server, channel, explorerCreatedDate(role, now), state.Name, level, exp, uint16(count), state.Wallets, state.Purchases)
}

func explorerNameBytes(name string) []byte {
	if name == "" {
		return nil
	}
	b, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(name))
	if err != nil {
		b = []byte(name)
	}
	if len(b) > 29 {
		b = b[:29]
	}
	return b
}

func explorerCharacterRow(role characters.Role, candidate bool, server byte) ([]byte, error) {
	key := uint32(role.ID)
	return gamewire.ExplorerCharacterRow(role.Profession, role.Growth, key, key, explorerNameBytes(role.Name), server, role.Awakening, role.Level, candidate)
}

// Roster 按 C# CollectionRoster 规则组装 5500 字节名单:未转职或职业 9/10
// 参与收藏;每个 (job,growth) 取一个代表(已登记优先,其次觉醒/等级/角色号);
// 末尾 100 个三元组给出每个职业分支已达成过的最高觉醒。
func (e *explorerClub) Roster(ctx context.Context, store *characters.Store, roles []characters.Role, q gamewire.ExplorerQuery, server byte, channel uint32) ([]byte, error) {
	registeredIDs, err := store.ExplorerRegisteredCharacters(ctx)
	if err != nil {
		return nil, err
	}
	registered := map[int64]bool{}
	for _, id := range registeredIDs {
		registered[id] = true
	}
	type classKey struct{ job, growth byte }
	classes := map[classKey][]characters.Role{}
	for _, r := range roles {
		if r.Growth == 0 && r.Profession != 9 && r.Profession != 10 {
			continue
		}
		k := classKey{r.Profession, r.Growth}
		classes[k] = append(classes[k], r)
	}
	keys := make([]classKey, 0, len(classes))
	for k := range classes {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].job != keys[j].job {
			return keys[i].job < keys[j].job
		}
		return keys[i].growth < keys[j].growth
	})
	if len(keys) > 100 {
		keys = keys[:100]
	}
	roster := make([]byte, gamewire.ExplorerRosterLength)
	for i, k := range keys {
		members := append([]characters.Role(nil), classes[k]...)
		sort.Slice(members, func(a, b int) bool {
			ra, rb := registered[members[a].ID], registered[members[b].ID]
			if ra != rb {
				return ra
			}
			if members[a].Awakening != members[b].Awakening {
				return members[a].Awakening > members[b].Awakening
			}
			if members[a].Level != members[b].Level {
				return members[a].Level > members[b].Level
			}
			return members[a].ID < members[b].ID
		})
		row, err := explorerCharacterRow(members[0], false, server)
		if err != nil {
			return nil, err
		}
		copy(roster[i*52:(i+1)*52], row)
		maxAwakening := byte(0)
		for _, m := range members {
			if m.Awakening > maxAwakening {
				maxAwakening = m.Awakening
			}
		}
		roster[5200+i*3] = k.job
		roster[5200+i*3+1] = k.growth
		roster[5200+i*3+2] = maxAwakening
	}
	return gamewire.ExplorerRoster(q, server, channel, roster)
}

// ClassAction 处理 1468 候选列表 / 1469 登记角色 / 1470 移除登记。
// server 是当前连接的频道身份(C# connection.Cn115ServerNo):候选/登记的
// 角色行与登记校验都以它为准,而不是写死 0。
func (e *explorerClub) ClassAction(ctx context.Context, store *characters.Store, role characters.Role, roles []characters.Role, opcode uint16, plain []byte, server byte) ([]byte, bool) {
	switch opcode {
	case gamewire.ExplorerCandidates:
		class, err := gamewire.DecodeExplorerClass(plain)
		if err != nil {
			return nil, false
		}
		var rows [][]byte
		sorted := append([]characters.Role(nil), roles...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
		for _, r := range sorted {
			if r.Profession != class.Job || r.Growth != class.Growth || r.Awakening < class.Awakening {
				continue
			}
			if len(rows) >= 255 {
				break
			}
			row, err := explorerCharacterRow(r, true, server)
			if err != nil {
				return nil, false
			}
			rows = append(rows, row)
		}
		body, err := gamewire.ExplorerCandidatesReply(server, rows)
		if err != nil {
			return nil, false
		}
		return body, true
	case gamewire.ExplorerRegister:
		req, err := gamewire.DecodeExplorerCharacterRegistration(plain)
		if err != nil {
			return gamewire.ExplorerPurchaseReply(false, 3), true
		}
		if req.Server != server || (req.Class.Awakening != 2 && req.Class.Awakening != 3) {
			return gamewire.ExplorerPurchaseReply(false, 3), true
		}
		var target *characters.Role
		for i := range roles {
			if roles[i].ID == int64(req.Character) {
				target = &roles[i]
				break
			}
		}
		if target == nil || target.Profession != req.Class.Job || target.Growth != req.Class.Growth || target.Awakening < req.Class.Awakening {
			return gamewire.ExplorerPurchaseReply(false, 3), true
		}
		ok, err := store.ExplorerRegisterCharacter(ctx, target.ID, req.Class.Job, req.Class.Growth)
		if err != nil || !ok {
			return gamewire.ExplorerPurchaseReply(false, 3), true
		}
		row, err := explorerCharacterRow(*target, false, server)
		if err != nil {
			return gamewire.ExplorerPurchaseReply(false, 3), true
		}
		body, err := gamewire.ExplorerCharacterReply(row)
		if err != nil {
			return gamewire.ExplorerPurchaseReply(false, 3), true
		}
		return body, true
	case gamewire.ExplorerRemove:
		class, err := gamewire.DecodeExplorerClass(plain)
		if err != nil {
			return nil, false
		}
		if class.Awakening != 2 && class.Awakening != 3 {
			return gamewire.ExplorerPurchaseReply(false, 3), true
		}
		ok, err := store.ExplorerRemoveCharacter(ctx, class.Job, class.Growth)
		if err != nil || !ok {
			return gamewire.ExplorerPurchaseReply(false, 3), true
		}
		return gamewire.ExplorerPurchaseReply(true, 3), true
	}
	return nil, false
}

// Purchase 结算 CMD1406 冒险团商店购买,成功回执 1 字节,失败回 0+u16(3)。
func (e *explorerClub) Purchase(ctx context.Context, store *characters.Store, role characters.Role, plain []byte, operation string, now time.Time) ([]byte, bool, error) {
	req, err := gamewire.DecodeExplorerPurchase(plain)
	if err != nil {
		return nil, false, err
	}
	shop, ok := e.catalog.Shops[req.Shop]
	if !ok {
		return gamewire.ExplorerPurchaseReply(false, 3), false, nil
	}
	offer, ok := shop.Offers[req.Item]
	if !ok {
		return gamewire.ExplorerPurchaseReply(false, 3), false, nil
	}
	rule := characters.ExplorerShopRule{Shop: shop.Index, Maximum: shop.Maximum, ExperiencePerPoint: shop.ExperiencePerPoint, PointsPerStep: shop.PointsPerStep, ResetPoints: shop.ResetPoints}
	required := e.catalog.RequiredCharacterExperience(offer.Level)
	status, err := store.ExplorerPurchase(ctx, role.ID, operation, characters.ExplorerPeriod(now), req.Shop, req.Item, req.Quantity, offer.Price, offer.Limit, required, rule, now.Unix(), func(qty uint32) (characters.MailAttachment, bool) {
		return e.attachment(req.Item, qty)
	})
	if err != nil {
		return nil, false, err
	}
	success := status == "applied" || status == "replayed"
	return gamewire.ExplorerPurchaseReply(success, 3), success, nil
}

func (e *explorerClub) bookGroups(book uint32) []characters.ExplorerBookGroup {
	if book > 1 || e.collection.Books[book] == nil {
		return nil
	}
	src := e.collection.Books[book].Groups
	out := make([]characters.ExplorerBookGroup, 0, len(src))
	for _, g := range src {
		out = append(out, characters.ExplorerBookGroup{Id: g.Id, Items: g.Items, Required: g.Required})
	}
	return out
}

// bookRewards 按 C# RegisterBook 规则转换完成组奖励:type 2 跳过,type 0 需要
// 能生成邮件附件,其他类型视为不支持(整次登记拒绝)。
func (e *explorerClub) bookRewards(book uint32, groupID uint32) ([]characters.MailAttachment, bool) {
	if book > 1 || e.collection.Books[book] == nil {
		return nil, false
	}
	g, ok := e.collection.Books[book].Group(groupID)
	if !ok {
		return nil, false
	}
	var out []characters.MailAttachment
	for _, r := range g.Rewards {
		switch r.Type {
		case 2:
			continue
		case 0:
			a, ok := e.attachment(r.Id, r.Count)
			if !ok {
				return nil, false
			}
			out = append(out, a)
		default:
			return nil, false
		}
	}
	return out, true
}

func (e *explorerClub) itemInfo(template uint32) (kind string, stackable bool, stackLimit uint32, durability uint16, ok bool) {
	if e.itemsDB != nil {
		var stack, limit int64
		var dur int64
		err := e.itemsDB.QueryRow(`SELECT kind,stackable,stack_limit,durability FROM items WHERE id=?`, template).Scan(&kind, &stack, &limit, &dur)
		if err == nil {
			return kind, stack != 0, uint32(limit), uint16(dur), true
		}
		var rowKind, rowType string
		err = e.itemsDB.QueryRow(`SELECT kind,type,stack_limit FROM item WHERE id=?`, template).Scan(&rowKind, &rowType, &limit)
		if err == nil {
			return rowType, rowKind == "stackable", uint32(limit), 0, true
		}
	}
	if e.gameplay != nil {
		if def, found := e.gameplay.Items[template]; found {
			return def.Kind, def.Stackable, def.StackLimit, def.Durability, true
		}
	}
	return "", false, 0, 0, false
}

// attachment 把物品模板号转换成单件邮件附件。物品信息来自 items.db(只读索引),
// 缺失时回退到 gameplay 目录;无法放入邮件栏位时返回 false。
func (e *explorerClub) attachment(template, count uint32) (characters.MailAttachment, bool) {
	if template == 0 || count == 0 {
		return characters.MailAttachment{}, false
	}
	kind, stackable, stackLimit, durability, ok := e.itemInfo(template)
	if !ok || kind == "" {
		return characters.MailAttachment{}, false
	}
	if stackable {
		if _, _, ok := catalog.StackableSlotRange(kind); !ok || kind == "[virtual]" {
			return characters.MailAttachment{}, false
		}
		if count > catalog.EffectiveStackLimit(stackLimit) {
			return characters.MailAttachment{}, false
		}
		return characters.MailAttachment{Template: template, Kind: kind, Count: count, StackLimit: stackLimit}, true
	}
	if count != 1 {
		return characters.MailAttachment{}, false
	}
	return characters.MailAttachment{Template: template, Kind: kind, Equipment: true, Count: 1, Durability: durability}, true
}

// EffectLevel mirrors Cn115ExplorerClub.EffectLevel: the account's adventure
// club level projected from the total contributed character experience. The
// client reads it from the actor detail stats footer to apply account-wide
// explorer bonuses.
func (e *explorerClub) EffectLevel(ctx context.Context, store *characters.Store) (uint32, error) {
	if e == nil || e.catalog == nil {
		return 0, nil
	}
	exp, err := store.ExplorerAccountExperience(ctx)
	if err != nil {
		return 0, err
	}
	level, _ := e.catalog.Project(int64(exp))
	return level, nil
}
