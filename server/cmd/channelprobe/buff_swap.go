package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
)

// buffSwapRuntime 承载 56.7.15 增益强化(Buff Swap)的目录、放置校验与编辑入口。
// 协议与规则对照 C# Cn115BuffSwap / Cn115BuffSwapHandler / PvfBuffSwapCatalog:
//
//	CMD1421 C2S 编辑(选技能 / 绑定或解除装备栏位) -> 回执 8 字节,再推 1361 快照
//	CMD1361 S2C 角色当前有效绑定快照(进城镇时也会下发)
type buffSwapRuntime struct {
	catalog   *catalog.BuffSwapCatalog
	equipment *catalog.PVFEquipmentLookup
}

func loadBuffSwapRuntime(a *pvf.Archive, equipment *catalog.PVFEquipmentLookup) (*buffSwapRuntime, error) {
	cat, err := catalog.ImportBuffSwapCatalog(a)
	if err != nil {
		return nil, err
	}
	if equipment == nil {
		return nil, fmt.Errorf("buff swap requires the PVF equipment lookup")
	}
	return &buffSwapRuntime{catalog: cat, equipment: equipment}, nil
}

// buffSwapTargetType 是 C# Cn115EquipmentSlots.Type/OriginalType 在增益强化
// 目标范围(target 0..26)内的对应表。
func buffSwapTargetType(target byte) (string, bool) {
	switch target {
	case 0:
		return "[hat avatar]", true
	case 1:
		return "[hair avatar]", true
	case 2:
		return "[face avatar]", true
	case 3:
		return "[coat avatar]", true
	case 4:
		return "[pants avatar]", true
	case 5:
		return "[shoes avatar]", true
	case 6:
		return "[breast avatar]", true
	case 7:
		return "[waist avatar]", true
	case 8:
		return "[skin avatar]", true
	case 9:
		return "[aurora avatar]", true
	case 10:
		return "[weapon avatar]", true
	case 12:
		return "[weapon]", true
	case 13:
		return "[title name]", true
	case 14:
		return "[coat]", true
	case 15:
		return "[shoulder]", true
	case 16:
		return "[pants]", true
	case 17:
		return "[shoes]", true
	case 18:
		return "[waist]", true
	case 19:
		return "[amulet]", true
	case 20:
		return "[wrist]", true
	case 21:
		return "[ring]", true
	case 22:
		return "[support]", true
	case 23:
		return "[magic stone]", true
	case 24:
		return "[weapon]", true
	case 25:
		return "[earring]", true
	case 26:
		return "[creature]", true
	default:
		return "", false
	}
}

func buffSwapShape(kind string) string {
	switch {
	case strings.HasSuffix(kind, " avatar]"):
		return "avatar"
	case kind == "[creature]":
		return "creature"
	default:
		return "ordinary"
	}
}

// skillAllowed 对应 C# Cn115BuffSwap.SkillAllowed:职业分支支持该技能且已学习。
func (b *buffSwapRuntime) skillAllowed(ctx context.Context, store *characters.Store, role characters.Role, skill uint16) (bool, error) {
	if b == nil || b.catalog == nil {
		return false, nil
	}
	job, ok := catalog.BuffSwapJobToken(role.Profession)
	if !ok {
		return false, nil
	}
	if !b.catalog.Supports(job, role.Growth, skill) {
		return false, nil
	}
	if skill == 0 {
		return true, nil
	}
	return store.HasLearnedSkill(ctx, role.ID, skill)
}

// itemAllows 对应 C# Cn115BuffSwap.Allows:
//   - target 只能落在 0..26 且排除 11(光环装扮)
//   - 物品必须能放进穿戴栏 target(类型/等级/职业要求)
//   - 已穿在身上的物品只能对应自己所在的栏位
//   - 背包/装扮栏/宠物栏物品按所在空间校验形状
//   - 金库(2/49)只能绑普通装备且格位在容量内
//   - 账号金库(12)不参与
func (b *buffSwapRuntime) itemAllows(ctx context.Context, store *characters.Store, role characters.Role, target byte, item characters.Item) (bool, error) {
	if target > 26 || target == 11 {
		return false, nil
	}
	if b == nil || b.equipment == nil {
		return false, nil
	}
	def, ok := b.equipment.Item(item.Template)
	if !ok || def.Kind == "" || def.Stackable || def.Kind == "[odd]" {
		return false, nil
	}
	expected, ok := buffSwapTargetType(target)
	if !ok || def.Kind != expected {
		return false, nil
	}
	if target == 24 {
		// 副武器槽只属于流浪武士(女鬼剑第 4 转职)的光剑,与 C# FitsSubWeapon 一致。
		if role.Profession != 11 || role.Growth != 4 {
			return false, nil
		}
	}
	job, ok := catalog.BuffSwapJobToken(role.Profession)
	if !ok {
		return false, nil
	}
	if int(role.Level) < int(def.MinimumLevel) {
		return false, nil
	}
	// C# PvfEquipmentRules.Read 在缺少 [usable job] 时等价于 ["[all]"]。
	jobs := catalog.SectionTokens(def.Source, "[usable job]")
	if len(jobs) > 0 {
		allowed := false
		for _, j := range jobs {
			if j.Type == 6 && (j.Text == "[all]" || j.Text == job) {
				allowed = true
				break
			}
		}
		if !allowed {
			return false, nil
		}
	}
	shape := buffSwapShape(def.Kind)
	switch item.Space {
	case 3:
		return item.Slot == uint16(target), nil
	case 0:
		return shape == "ordinary" && !strings.HasPrefix(def.Kind, "[artifact "), nil
	case 1:
		return shape == "avatar", nil
	case 7:
		return shape == "creature", nil
	case characters.VaultSpace, characters.SecondVaultSpace:
		if shape != "ordinary" {
			return false, nil
		}
		page, err := store.VaultPage(ctx, role.ID, item.Space)
		if err != nil {
			return false, nil
		}
		return item.Slot < page.Capacity, nil
	default:
		return false, nil
	}
}

// snapshot 组装 CMD1361 快照:只保留当前技能仍被支持且绑定物品仍合法的项,
// 与 C# Cn115BuffSwap.Snapshot 一致。
func (b *buffSwapRuntime) snapshot(ctx context.Context, store *characters.Store, role characters.Role) ([]byte, error) {
	if b == nil || store == nil {
		return gamewire.BuffSwapSnapshot(0, nil)
	}
	skill, regs, err := store.ReadBuffSwap(ctx, role.ID)
	if err != nil {
		return nil, err
	}
	allowed, err := b.skillAllowed(ctx, store, role, skill)
	if err != nil {
		return nil, err
	}
	if !allowed {
		skill = 0
	}
	var entries []gamewire.BuffSwapEntry
	for _, reg := range regs {
		if reg.Target >= gamewire.BuffSwapSkillTarget || reg.Item.Space == gamewire.BuffSwapEmptySpace || reg.Item.Slot == 0xffff {
			continue
		}
		ok, err := b.itemAllows(ctx, store, role, reg.Target, reg.Item)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		entries = append(entries, gamewire.BuffSwapEntry{Target: reg.Target, Space: reg.Item.Space, Slot: reg.Item.Slot})
	}
	return gamewire.BuffSwapSnapshot(skill, entries)
}

// edit 对应 C# Cn115BuffSwap.Edit + Cn115BuffSwapHandler:任何校验/持久化失败都
// 返回失败回执(0 + u16 19),成功返回 8 字节成功回执(重放时返回已存回执)。
func (b *buffSwapRuntime) edit(ctx context.Context, store *characters.Store, role characters.Role, plain []byte, sequence uint16, inTown bool) (response []byte, success bool, reason string) {
	fail := func(format string, args ...any) ([]byte, bool, string) {
		return gamewire.BuffSwapResult(false, gamewire.BuffSwapErrorCode), false, fmt.Sprintf(format, args...)
	}
	if !inTown {
		return fail("buff editing requires town")
	}
	if b == nil || store == nil {
		return fail("buff swap catalog unavailable")
	}
	req, err := gamewire.ParseBuffSwapRequest(plain)
	if err != nil {
		return fail("%v", err)
	}
	if req.Target > gamewire.BuffSwapSkillTarget {
		return fail("invalid buff target %d", req.Target)
	}
	allowed, err := b.skillAllowed(ctx, store, role, req.Skill)
	if err != nil {
		return fail("buff skill check: %v", err)
	}
	if !allowed {
		return fail("unsupported or unlearned buff skill %d", req.Skill)
	}
	var source *characters.Item
	if req.Target == gamewire.BuffSwapSkillTarget {
		if !req.Empty() {
			return fail("skill selection must have an empty source")
		}
	} else if !req.Empty() {
		if req.Slot > 32767 {
			return fail("invalid buff source slot %d", req.Slot)
		}
		items, err := store.Items(ctx, role.ID)
		if err != nil {
			return fail("load items: %v", err)
		}
		for i := range items {
			if items[i].ID != 0 && items[i].Space == req.Space && items[i].Slot == req.Slot {
				it := items[i]
				source = &it
				break
			}
		}
		if source == nil {
			return fail("invalid buff equipment source sp=%d slot=%d", req.Space, req.Slot)
		}
		ok, err := b.itemAllows(ctx, store, role, req.Target, *source)
		if err != nil {
			return fail("buff equipment check: %v", err)
		}
		if !ok {
			return fail("invalid buff equipment source %d at %d/%d", source.Template, source.Space, source.Slot)
		}
	}
	hash := sha256.Sum256(plain)
	// 与 C# 回放键等价:同角色同序列号同请求命中同一条回执;序列号复用但请求
	// 不同则键不同,不会被误判成重放。
	key := fmt.Sprintf("buff-swap:%d:%d:%x", role.ID, sequence, plain)
	if len(key) > 128 {
		sum := sha256.Sum256([]byte(key))
		key = fmt.Sprintf("buff-swap:%d:%d:%x", role.ID, sequence, sum[:16])
	}
	replayed, stored, err := store.SaveBuffSwap(ctx, role.ID, req.Skill, req.Target, source, key, hash[:], gamewire.BuffSwapResult(true, gamewire.BuffSwapErrorCode), time.Now())
	if err != nil {
		return fail("%v", err)
	}
	if replayed && len(stored) == 8 {
		response = stored
	} else {
		response = gamewire.BuffSwapResult(true, gamewire.BuffSwapErrorCode)
	}
	return response, true, ""
}
