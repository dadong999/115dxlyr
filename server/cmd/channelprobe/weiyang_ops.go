package main

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
)

// ---------------------------------------------------------------------------
// 云上长安 (未央幻境) 制作协议: C1784 辟邪玉合成 / C1785 辟邪玉封印 /
// C1823 司南合成 / C1824 司南融合。
//
// 语义对照 C# Cn115WeiyangCraftHandler + Cn115WeiyangCraftRequests:
//   - 输入物品位于空间 47(辟邪玉) / 48(司南),状态均为 212 字节(item_growth);
//   - 材料(辟邪玉魂 490015887 / 玉荣精华 490015886)是主背包堆叠物品;
//   - 成功回 16 字节结果,失败回 16 字节失败包(错误码在偏移 1 的 u16);
//   - 无论成败都先推 cat0 op14 的物品增量与主背包快照,应答最后发。
// ---------------------------------------------------------------------------

var (
	weiyangCatalog  *catalog.WeiyangCatalog
	weiyangArchive  *pvf.Archive
	weiyangItemsDB  *sql.DB
	weiyangMetaMu   sync.Mutex
	weiyangMetaMemo = map[uint32]weiyangItemMeta{}
	// weiyangMetaHook 允许测试注入物品元数据(不依赖 items.db)。
	weiyangMetaHook func(template uint32) (weiyangItemMeta, bool)
)

// weiyangItemMeta 是辟邪玉/司南物品脚本里制作需要的字段。
type weiyangItemMeta struct {
	Kind   string
	Rarity string
	Attach string
	Mounts []catalog.WeiyangColor
}

// initWeiyangCatalog 在启动时装载云上长安规则表与 items.db 只读索引。
func initWeiyangCatalog(a *pvf.Archive, scriptCachePath string) {
	if a == nil {
		return
	}
	cat, err := catalog.ImportWeiyangCatalog(a)
	if err != nil {
		fmt.Fprintf(os.Stderr, "weiyang catalog unavailable: %v\n", err)
		return
	}
	weiyangCatalog = cat
	weiyangArchive = a
	if scriptCachePath != "" {
		itemsPath := filepath.Join(filepath.Dir(scriptCachePath), "items.db")
		if info, statErr := os.Stat(itemsPath); statErr == nil && info.Size() > 0 {
			if db, openErr := openReadOnly(itemsPath); openErr == nil {
				weiyangItemsDB = db
			}
		}
	}
	fmt.Fprintf(os.Stderr, "weiyang catalog ready: floors=%d real=%d virtual=%d compound=%d outcomes=%d/%d\n",
		len(cat.Floors), len(cat.Real), len(cat.Virtual), len(cat.Compound), len(cat.OutcomesReal), len(cat.OutcomesVirtual))
}

// weiyangItemMetaOf 解析一件物品的 [rarity]/[attach type]/[mounting slot]。
func weiyangItemMetaOf(template uint32) (weiyangItemMeta, bool) {
	if weiyangMetaHook != nil {
		return weiyangMetaHook(template)
	}
	weiyangMetaMu.Lock()
	defer weiyangMetaMu.Unlock()
	if meta, ok := weiyangMetaMemo[template]; ok {
		return meta, meta.Kind != ""
	}
	meta := weiyangItemMeta{}
	if weiyangItemsDB == nil || weiyangArchive == nil {
		return meta, false
	}
	var kind, source string
	if err := weiyangItemsDB.QueryRow(`SELECT kind,COALESCE(source,'') FROM items WHERE id=?`, template).Scan(&kind, &source); err != nil {
		return meta, false
	}
	meta.Kind = kind
	if source != "" {
		if toks, err := weiyangArchive.Tokens(source); err == nil {
			weiyangParseItemMeta(toks, &meta)
		}
	}
	weiyangMetaMemo[template] = meta
	return meta, true
}

func weiyangParseItemMeta(toks []pvf.Token, meta *weiyangItemMeta) {
	for i := 0; i < len(toks); i++ {
		if toks[i].Type != 3 {
			continue
		}
		label := strings.ToLower(strings.TrimSpace(toks[i].Text))
		switch label {
		case "[rarity]":
			if i+1 < len(toks) && toks[i+1].Type == 0 {
				switch toks[i+1].Value {
				case 2:
					meta.Rarity = "rare"
				case 3:
					meta.Rarity = "unique"
				case 6:
					meta.Rarity = "legendary"
				case 4:
					meta.Rarity = "epic"
				}
			}
		case "[attach type]":
			if i+1 < len(toks) && (toks[i+1].Type == 6 || toks[i+1].Type == 3) {
				meta.Attach = strings.ToLower(strings.TrimSpace(toks[i+1].Text))
			}
		case "[mounting slot]":
			j := i + 1
			for j < len(toks) && toks[j].Type != 3 {
				if toks[j].Type == 6 || toks[j].Type == 4 {
					if color, ok := catalog.WeiyangMountOf(toks[j].Text); ok {
						meta.Mounts = append(meta.Mounts, color)
					}
				}
				j++
			}
		}
	}
}

// weiyangOpsDispatch 处理云上长安的四个制作操作码。
// weiyangOpsDispatch 保留兼容:云上长安协议已按一协议一文件注册到 cn115_opNNN.go。
func weiyangOpsDispatch(env compatOpEnv) (bool, error) {
	return cn115ProtoDispatch(env)
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func weiyangStateUsable(state []byte, template uint32) bool {
	if len(state) != 212 {
		return false
	}
	if binary.LittleEndian.Uint32(state[2:6]) != template {
		return false
	}
	// 109 = 过期/封印锁, 96 = 排序锁(C# Cn110InventorySortLocks)。
	return state[109] == 0 && state[96] == 0
}

func weiyangReadOptions(state []byte, real bool) []catalog.WeiyangOption {
	var out []catalog.WeiyangOption
	for i := 0; i < 4; i++ {
		id := state[128+i]
		if id == 0 {
			continue
		}
		v := int(state[132+i])
		if real {
			v = int(int8(state[132+i]))
		}
		out = append(out, catalog.WeiyangOption{ID: id, Value: v})
	}
	return out
}

func weiyangApplyOptions(state []byte, real bool, options []catalog.WeiyangOption) {
	for i := 0; i < 4; i++ {
		state[128+i] = 0
		state[132+i] = 0
	}
	for i, opt := range options {
		if i >= 4 {
			break
		}
		state[128+i] = opt.ID
		if real {
			state[132+i] = byte(int8(opt.Value))
		} else {
			state[132+i] = byte(opt.Value)
		}
	}
}

func weiyangAbs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// weiyangSanitizeOption 按 PVF 规则夹取词条数值,并剔除未知编号。
func weiyangSanitizeOption(opt catalog.WeiyangOption, real bool) (catalog.WeiyangOption, bool) {
	rule, ok := weiyangCatalog.OddRule(opt.ID, real)
	if !ok {
		return opt, false
	}
	v := opt.Value
	if v < rule.Minimum {
		v = rule.Minimum
	}
	if v > rule.Maximum {
		v = rule.Maximum
	}
	if real && rule.Minimum < 0 && v == 0 {
		v = 1
	}
	if !real && v < 0 {
		v = 0
	}
	return catalog.WeiyangOption{ID: opt.ID, Value: v}, true
}

// weiyangMergeOptions 把两份词条按编号合并(保留绝对值大的数值),并补足到 want 条。
func weiyangMergeOptions(first, second []catalog.WeiyangOption, real bool, want int) []catalog.WeiyangOption {
	if want <= 0 {
		return nil
	}
	merged := make([]catalog.WeiyangOption, 0, want)
	seen := map[byte]int{}
	add := func(o catalog.WeiyangOption) {
		clean, ok := weiyangSanitizeOption(o, real)
		if !ok {
			return
		}
		if idx, dup := seen[clean.ID]; dup {
			if weiyangAbs(clean.Value) > weiyangAbs(merged[idx].Value) {
				merged[idx] = clean
			}
			return
		}
		seen[clean.ID] = len(merged)
		merged = append(merged, clean)
	}
	for _, o := range first {
		add(o)
	}
	for _, o := range second {
		add(o)
	}
	if len(merged) == 0 {
		return nil
	}
	// 词条数不足时按合并池循环补齐(合成允许重复词条,对照
	// compound.real.option-selection/value/duplicates 的重复语义)。
	for i := 0; len(merged) < want; i++ {
		merged = append(merged, merged[i%len(merged)])
	}
	if len(merged) > want {
		merged = merged[:want]
	}
	return merged
}

func weiyangWeightedPick(weights []int) (int, bool) {
	total := 0
	for _, w := range weights {
		if w > 0 {
			total += w
		}
	}
	if total <= 0 {
		return 0, false
	}
	roll := rand.Intn(total)
	for i, w := range weights {
		if w <= 0 {
			continue
		}
		if roll < w {
			return i, true
		}
		roll -= w
	}
	return 0, false
}

// weiyangOddSource 是一件已校验的辟邪玉输入。
type weiyangOddSource struct {
	item  characters.WeiyangItem
	meta  weiyangItemMeta
	real  bool
	trade string
}

func weiyangLoadOdd(env compatOpEnv, role int64, slot int32, template uint32) (weiyangOddSource, error) {
	var out weiyangOddSource
	ctx := context.Background()
	if slot < 0 || slot >= 200 {
		return out, fmt.Errorf("invalid odd slot")
	}
	item, ok, err := env.store.WeiyangItemAt(ctx, role, characters.WeiyangOddSpace, int16(slot))
	if err != nil {
		return out, err
	}
	if !ok || item.Template != template || !weiyangStateUsable(item.State, template) {
		return out, fmt.Errorf("odd source is absent or changed")
	}
	meta, found := weiyangItemMetaOf(template)
	if !found || meta.Kind != "[odd]" {
		return out, fmt.Errorf("odd source is not an odd item")
	}
	if meta.Attach == "[trade]" {
		out.trade = "trade"
	} else if meta.Attach == "[sealing]" {
		if item.State[13] == 1 {
			out.trade = "seal"
		} else {
			out.trade = "unseal"
		}
	} else {
		return out, fmt.Errorf("unsupported odd attachment %q", meta.Attach)
	}
	real := len(meta.Mounts) == 1 && meta.Mounts[0] == catalog.WeiyangMountReal
	for _, m := range meta.Mounts {
		if m == catalog.WeiyangMountReal && !real {
			return out, fmt.Errorf("mixed odd mounting")
		}
	}
	if real != (slot < 100) {
		return out, fmt.Errorf("odd compartment mismatch")
	}
	if meta.Rarity == "" {
		return out, fmt.Errorf("missing odd rarity")
	}
	out.item = item
	out.meta = meta
	out.real = real
	return out, nil
}

// weiyangPlanDebits 规划主背包里某材料从哪些堆叠格扣除。
func weiyangPlanDebits(env compatOpEnv, role int64, preferred int32, template, count uint32) ([]characters.WeiyangDebit, error) {
	if count == 0 {
		return nil, nil
	}
	items, err := env.store.Items(context.Background(), role)
	if err != nil {
		return nil, err
	}
	type stack struct {
		slot     int16
		quantity uint32
	}
	var stacks []stack
	for _, it := range items {
		if it.Space != 0 || it.Template != template || it.Quantity == 0 {
			continue
		}
		stacks = append(stacks, stack{slot: int16(it.Slot), quantity: it.Quantity})
	}
	if len(stacks) == 0 {
		return nil, fmt.Errorf("material %d is absent", template)
	}
	// 请求里的材料格优先,其余按格位升序。
	for i := 0; i < len(stacks); i++ {
		if int32(stacks[i].slot) == preferred {
			stacks[0], stacks[i] = stacks[i], stacks[0]
			break
		}
	}
	var out []characters.WeiyangDebit
	left := count
	for _, s := range stacks {
		if left == 0 {
			break
		}
		take := s.quantity
		if take > left {
			take = left
		}
		out = append(out, characters.WeiyangDebit{Space: 0, Slot: s.slot, Template: template, Count: take})
		left -= take
	}
	if left > 0 {
		return nil, fmt.Errorf("material %d is insufficient", template)
	}
	return out, nil
}

// weiyangSendCommitResult 发送增量、背包快照与最终应答(顺序对照 C# handler:
// 增量/快照在前,应答最后)。
func weiyangSendCraftResult(env compatOpEnv, response []byte, writes []characters.WeiyangWrite) error {
	for _, w := range writes {
		if w.State == nil {
			core := gamewire.WeiyangRemovedCore(w.Slot)
			if body, err := gamewire.WeiyangUpdate(w.Space, w.Slot, core); err == nil {
				_ = env.send(0, 14, body)
			}
			continue
		}
		if body, err := gamewire.WeiyangUpdate(w.Space, w.Slot, w.State); err == nil {
			_ = env.send(0, 14, body)
		}
	}
	_ = cn115PushBags(env)
	return env.send(1, env.op, response)
}

func weiyangCraftFailure(env compatOpEnv) error {
	_ = cn115PushBags(env)
	return env.send(1, env.op, gamewire.WeiyangCraftFailure(1))
}

// ---------------------------------------------------------------------------
// C1784 辟邪玉合成
// ---------------------------------------------------------------------------

// weiyangMountsMatch 判断结果候选的插槽颜色集合是否与输入物品一致。
func weiyangMountsMatch(a, b []catalog.WeiyangColor) bool {
	if len(a) != len(b) {
		return false
	}
	counts := map[catalog.WeiyangColor]int{}
	for _, x := range a {
		counts[x]++
	}
	for _, x := range b {
		counts[x]--
		if counts[x] < 0 {
			return false
		}
	}
	return true
}

func weiyangIdentityCompound(req gamewire.WeiyangCompoundRequest) []byte {
	req.Prefix = 0
	return gamewire.BuildWeiyangCompound(req)
}

// ---------------------------------------------------------------------------
// C1785 辟邪玉封印
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// C1823 司南合成 (四合一)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// C1824 司南融合 (Tail=0 材料重铸词条 / Tail=47 虚玉灌注魔力)
// ---------------------------------------------------------------------------

// openReadOnly 以只读不可变方式打开一个 sqlite 文件(items.db 等静态索引)。
func openReadOnly(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	source := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(abs), "/"), RawQuery: "mode=ro&immutable=1"}
	return sql.Open("sqlite", source.String())
}
