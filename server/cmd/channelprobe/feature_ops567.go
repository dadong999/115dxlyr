package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/rand"
	"sort"
	"strings"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// resonanceCat567 is the shared symbol emblem resonance catalog loaded at
// startup; emblem fame also reads it.
var resonanceCat567 *catalog.SymbolResonance567Catalog

const (
	avatarFailureCode567      = 23
	inheritanceFailureCode567 = 1
	emblemFailureCode567      = 105
	resonanceMaterialError567 = 22
	rareRecastGold567         = 5000000
	avatarBagSlots567         = 640
	emblemSlotFirst567        = 289
	emblemSlotLast567         = 360
)

func featureKey567(env compatOpEnv, family string) string {
	if k := env.replayKey(family, env.plain); k != "" {
		return k
	}
	h := sha256.Sum256(env.plain)
	return fmt.Sprintf("%s:local:%d:%d:%x", family, env.roleID(), env.seq, h[:8])
}

func featureItems567(env compatOpEnv) ([]characters.Item, error) {
	if env.store == nil || env.role == nil {
		return nil, fmt.Errorf("missing store or role")
	}
	return env.store.Items(context.Background(), env.role.ID)
}

func findItem567(items []characters.Item, space byte, slot uint16) (characters.Item, bool) {
	for _, it := range items {
		if it.Space == space && it.Slot == slot {
			return it, true
		}
	}
	return characters.Item{}, false
}

func stackDef567(env compatOpEnv, template uint32) (catalog.Item, bool) {
	if env.tickets == nil {
		return catalog.Item{}, false
	}
	return env.tickets.StackableDef(template)
}

func stackLimit567(env compatOpEnv, template uint32) uint32 {
	def, ok := stackDef567(env, template)
	if !ok {
		return 0
	}
	return catalog.EffectiveStackLimit(def.StackLimit)
}

func refreshBagsAfter567(env compatOpEnv, reason string, items []characters.Item) error {
	ctx := context.Background()
	gold, err := env.store.Gold(ctx, env.role.ID)
	if err != nil {
		return err
	}
	if err = env.send(0, 13, gamewire.MainInventorySnapshot(items, gold)); err != nil {
		return err
	}
	if err = env.send(0, 13, gamewire.AvatarInventoryList(0, spaceRowsFor(items, 1))); err != nil {
		return err
	}
	if env.refreshActorDetail != nil && !env.refreshActorDetail(reason, items, env.role.ID, true) {
		return fmt.Errorf("actor detail refresh failed")
	}
	return nil
}

func sendEmblemProgress567(env compatOpEnv, role int64) error {
	if env.emblemCat == nil || env.store == nil || role <= 0 {
		return nil
	}
	progress, err := env.store.EmblemUpgradeProgress567(context.Background(), role)
	if err != nil {
		return nil
	}
	vals := make([][2]uint32, 0, len(env.emblemCat.Guarantees))
	for _, g := range env.emblemCat.Guarantees {
		vals = append(vals, [2]uint32{uint32(g.Grade), uint32(progress[g.Grade])})
	}
	if len(vals) != 3 {
		return nil
	}
	body, err := gamewire.EmblemUpgradeProgress(vals)
	if err != nil {
		return nil
	}
	return env.send(0, 2909, body)
}

// symbolSymbols567 mirrors Cn115SymbolEmblemResonance.ReadSymbols.
func symbolSymbols567(env compatOpEnv, role int64) []byte {
	if env.resonanceCat == nil || env.store == nil || role <= 0 {
		return nil
	}
	state, err := env.store.SymbolResonance567(context.Background(), role)
	if err != nil {
		return nil
	}
	var symbols []byte
	if state.Exists && len(state.Symbols) == 15 {
		symbols = append([]byte(nil), state.Symbols...)
	} else {
		symbols = env.resonanceCat.DefaultSymbols()
	}
	for typ := byte(0); typ < 5; typ++ {
		if _, err := env.resonanceCat.ResolveSlot(symbols, typ); err != nil {
			symbols = env.resonanceCat.DefaultSymbols()
			break
		}
	}
	synced, err := env.resonanceCat.SyncMultiColor(symbols)
	if err != nil {
		return nil
	}
	return synced
}

// symbolBoard567 mirrors Cn115SymbolEmblemResonance.ReadBoard.
func symbolBoard567(env compatOpEnv, role int64) []byte {
	idle, err := gamewire.EncodeSymbolResonanceBoard(nil, 0, nil)
	if err != nil || env.resonanceCat == nil || env.store == nil || role <= 0 {
		return idle
	}
	state, err := env.store.SymbolResonance567(context.Background(), role)
	if err != nil || !state.Exists || state.RulesHash != env.resonanceCat.RulesHash || len(state.Board) != gamewire.SymbolResonanceBoardSize {
		return idle
	}
	if state.Board[0x30] != 0 {
		if _, err := gamewire.ParseSymbolResonanceActiveCards(state.Board); err != nil {
			return idle
		}
	}
	return append([]byte(nil), state.Board...)
}

func sendSymbolBoard567(env compatOpEnv, board []byte) error {
	if len(board) != gamewire.SymbolResonanceBoardSize {
		return fmt.Errorf("invalid symbol board")
	}
	wire, err := gamewire.SymbolResonanceSnapshot(board)
	if err != nil {
		return err
	}
	return env.send(0, 2911, wire)
}

// ---------------------------------------------------------------------------
// C202 avatar disjoint
// ---------------------------------------------------------------------------

func handleAvatarDisjoint567(env compatOpEnv) error {
	if env.role == nil || env.store == nil || len(env.raw) < 13 {
		return nil
	}
	fail := func(reason string, err error) error {
		extra := map[string]any{"reason": reason}
		if err != nil {
			extra["error"] = err.Error()
		}
		env.log("avatar_disjoint_rejected", extra)
		return env.send(1, 202, gamewire.AvatarDisjointFailure(avatarFailureCode567))
	}
	req, err := gamewire.ParseAvatarDisjoint(env.plain)
	if err != nil {
		return fail("bad_request", err)
	}
	if env.avatarDisj == nil || env.emblemCat == nil || !env.town() {
		return fail("unavailable", nil)
	}
	items, err := featureItems567(env)
	if err != nil {
		return fail("inventory", err)
	}
	source, ok := findItem567(items, 1, req.Slot)
	if !ok || source.ID <= 0 || source.Template != req.Item || len(source.State) != 212 ||
		binary.LittleEndian.Uint32(source.State[2:]) != req.Item || source.AvatarLook.ID != 0 {
		return fail("missing_source", nil)
	}
	meta, ok := catalog.ReadEquipmentMeta567(env.tickets, req.Item)
	if !ok || !strings.HasSuffix(meta.Kind, " avatar]") {
		return fail("not_avatar", nil)
	}
	for _, v := range meta.Impossible {
		if v == "disjoint" || v == "[disjoint]" {
			return fail("prohibited", nil)
		}
	}
	if meta.HasCategory("disjoint") {
		return fail("prohibited", nil)
	}
	rolls, ok := env.avatarDisj.Rolls[meta.Grade]
	if !ok {
		return fail("no_rule", nil)
	}
	counts := map[uint32]uint32{}
	for _, weights := range rolls {
		roll := rand.Intn(100)
		picked := -1
		for i, w := range weights {
			if roll < w {
				picked = i
				break
			}
			roll -= w
		}
		if picked < 0 || picked >= len(catalog.AvatarDisjointGrades567) {
			return fail("unresolved_reward", nil)
		}
		pool := env.avatarDisj.Pools[catalog.AvatarDisjointGrades567[picked]]
		if len(pool) == 0 {
			return fail("empty_pool", nil)
		}
		id := pool[rand.Intn(len(pool))]
		counts[id]++
	}
	var grants []characters.StackGrant567
	keys := make([]uint32, 0, len(counts))
	for id := range counts {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, id := range keys {
		def, ok := stackDef567(env, id)
		if !ok || def.Kind != "[avatar emblem]" {
			return fail("missing_reward_emblem", nil)
		}
		grants = append(grants, characters.StackGrant567{Template: id, Count: counts[id], StackLimit: def.StackLimit})
	}
	if len(grants) == 0 {
		return fail("empty_rewards", nil)
	}
	key := featureKey567(env, "avatar-disjoint")
	res, _, err := env.store.AvatarDisjoint567(context.Background(), env.role.ID, key, env.plain,
		characters.AvatarDisjointSource567{ID: source.ID, Slot: req.Slot, Template: req.Item}, grants)
	if err != nil {
		return fail("commit", err)
	}
	rewards := make([]gamewire.AvatarDisjointReward, 0, len(res.Rewards))
	for _, r := range res.Rewards {
		rewards = append(rewards, gamewire.AvatarDisjointReward{Slot: r.Slot, Item: r.Item, Count: r.Count})
	}
	body, err := gamewire.AvatarDisjointSuccess(req.Slot, rewards)
	if err != nil {
		return fail("encode", err)
	}
	if err = env.send(1, 202, body); err != nil {
		return err
	}
	latest, ierr := featureItems567(env)
	if ierr == nil {
		if err = refreshBagsAfter567(env, "avatar_disjoint", latest); err != nil {
			return err
		}
	}
	env.log("avatar_disjoint_applied", map[string]any{"slot": req.Slot, "item": req.Item, "rewards": len(rewards)})
	return nil
}

// ---------------------------------------------------------------------------
// C795 avatar recast
// ---------------------------------------------------------------------------

func handleAvatarRecast567(env compatOpEnv) error {
	if env.role == nil || env.store == nil || len(env.raw) < 13 {
		return nil
	}
	fail := func(reason string, err error) error {
		extra := map[string]any{"reason": reason}
		if err != nil {
			extra["error"] = err.Error()
		}
		env.log("avatar_recast_rejected", extra)
		return env.send(1, 795, gamewire.AvatarRecastFailure(avatarFailureCode567))
	}
	req, err := gamewire.ParseAvatarRecast(env.plain)
	if err != nil {
		return fail("bad_request", err)
	}
	if env.avatarRecast == nil || !env.town() {
		return fail("unavailable", nil)
	}
	job, ok := catalog.BuffSwapJobToken(env.role.Profession)
	if !ok {
		return fail("job", nil)
	}
	parts, ok := env.avatarRecast.Jobs[job]
	if !ok {
		return fail("no_job_rules", nil)
	}
	items, err := featureItems567(env)
	if err != nil {
		return fail("inventory", err)
	}
	var part *catalog.AvatarRecastPart567
	var sources []characters.AvatarRecastSource567
	for _, s := range req.Sources {
		it, found := findItem567(items, 1, s.Slot)
		if !found || it.ID <= 0 || it.Template != s.Item || len(it.State) != 212 ||
			binary.LittleEndian.Uint32(it.State[2:]) != s.Item || it.State[109] != 0 || it.State[96] != 0 ||
			it.AvatarLook.ID != 0 {
			return fail("missing_source", nil)
		}
		meta, ok := catalog.ReadEquipmentMeta567(env.tickets, s.Item)
		if !ok {
			return fail("missing_meta", nil)
		}
		p, ok := parts[meta.Kind]
		if !ok || part != nil && part.Type != p.Type {
			return fail("part_mismatch", nil)
		}
		wantGrade := 2
		if req.Mode == 1 {
			wantGrade = p.Grade
		}
		if meta.Grade != wantGrade {
			return fail("grade", nil)
		}
		for _, v := range meta.Impossible {
			if v == "disjoint" || v == "[disjoint]" {
				return fail("prohibited", nil)
			}
		}
		if meta.HasCategory("disjoint") {
			return fail("prohibited", nil)
		}
		// Final 1.1.0 reference allows [free], [trade] and [avatar trade]
		// sources (Cn115AvatarRecast.PvfUpgradeTicket attach switch).
		if meta.Attach != "[free]" && meta.Attach != "[trade]" && meta.Attach != "[avatar trade]" {
			return fail("attach", nil)
		}
		part = p
		sources = append(sources, characters.AvatarRecastSource567{ID: it.ID, Slot: s.Slot, Template: s.Item, State: it.State})
	}
	if part == nil {
		return fail("empty_sources", nil)
	}
	allowed, err := env.avatarRecast.Allows(part, req.Option, env.tickets)
	if err != nil || !allowed {
		return fail("option", err)
	}
	if req.Mode == 1 && len(part.Alternatives) == 0 {
		return fail("no_alternatives", nil)
	}
	// Final 1.1.0 reference no longer charges gold for rare recast.
	goldCost := uint32(0)
	target := part.CloneItem
	if len(part.Alternatives) != 0 && rand.Intn(10000) >= 500 {
		total := 0
		for _, alt := range part.Alternatives {
			total += alt.Weight
		}
		roll := rand.Intn(total)
		for _, alt := range part.Alternatives {
			if roll < alt.Weight {
				target = alt.Item
				break
			}
			roll -= alt.Weight
		}
	}
	key := featureKey567(env, "avatar-recast")
	res, _, err := env.store.AvatarRecast567(context.Background(), env.role.ID, key, env.plain, sources, target, byte(req.Option), goldCost)
	if err != nil {
		return fail("commit", err)
	}
	// Build the response from the committed result so replays stay identical.
	replayReq := req
	body := gamewire.AvatarRecastSuccess(replayReq, res.Slot, res.Item, res.Instance)
	if err = env.send(1, 795, body); err != nil {
		return err
	}
	latest, ierr := featureItems567(env)
	if ierr == nil {
		if err = refreshBagsAfter567(env, "avatar_recast", latest); err != nil {
			return err
		}
	}
	env.log("avatar_recast_applied", map[string]any{"mode": req.Mode, "slot": res.Slot, "item": res.Item, "option": req.Option})
	return nil
}

// ---------------------------------------------------------------------------
// C1722 equipment inheritance
// ---------------------------------------------------------------------------

func exchangeInheritState567(target, other []byte) ([]byte, error) {
	if len(target) != 212 || len(other) != 212 || target[60] > 2 || other[60] > 2 {
		return nil, fmt.Errorf("invalid inheritance equipment or embedded emblem extent")
	}
	if other[10]&0x1f > 31 || binary.LittleEndian.Uint32(other[14:]) == 0xffffffff || other[87] > 127 {
		return nil, fmt.Errorf("invalid equipment enhancement state")
	}
	out := append([]byte(nil), target...)
	out[10] = out[10]&0xe0 | other[10]&0x1f
	copy(out[14:22], other[14:22])
	out[87] = other[87]
	copy(out[60:69], other[60:69])
	copy(out[121:123], other[121:123])
	copy(out[175:185], other[175:185])
	out[123] |= 2
	return out, nil
}

func handleEquipmentInheritance567(env compatOpEnv) error {
	if env.role == nil || env.store == nil || len(env.raw) < 13 {
		return nil
	}
	fail := func(reason string, err error) error {
		extra := map[string]any{"reason": reason}
		if err != nil {
			extra["error"] = err.Error()
		}
		env.log("inheritance_rejected", extra)
		latest, ierr := featureItems567(env)
		if ierr == nil {
			_ = refreshBagsAfter567(env, "inheritance_rejected", latest)
		}
		return env.send(1, 1722, gamewire.EquipmentInheritFailure(inheritanceFailureCode567))
	}
	req, err := gamewire.ParseEquipmentInheritance(env.plain)
	if err != nil {
		return fail("bad_request", err)
	}
	if env.inheritCat == nil || env.tickets == nil {
		return fail("unavailable", nil)
	}
	if req.Mode != 0 {
		return fail("mode", nil)
	}
	for _, e := range req.Entries {
		if e.Variant != 0 {
			return fail("variant", nil)
		}
	}
	items, err := featureItems567(env)
	if err != nil {
		return fail("inventory", err)
	}
	type pair struct {
		entry gamewire.InheritEntry
		a, b  characters.Item
	}
	used := map[int64]bool{}
	var pairs []pair
	lookupOwned := func(sel gamewire.InheritItem) (characters.Item, error) {
		if sel.Space != 0 && sel.Space != 3 || sel.Slot < 0 {
			return characters.Item{}, fmt.Errorf("invalid inheritance address")
		}
		it, ok := findItem567(items, sel.Space, uint16(sel.Slot))
		if !ok || it.ID <= 0 || it.Template != sel.Template {
			return characters.Item{}, fmt.Errorf("inheritance equipment is no longer in its owned slot")
		}
		if used[it.ID] {
			return characters.Item{}, fmt.Errorf("duplicate inheritance equipment")
		}
		if len(it.State) != 212 || it.State[13] != 0 || it.State[109] != 0 || it.State[96] != 0 || it.State[19] > 4 {
			return characters.Item{}, fmt.Errorf("sealed, locked or invalid inheritance equipment")
		}
		used[it.ID] = true
		return it, nil
	}
	costs := map[uint32]uint32{}
	for _, e := range req.Entries {
		a, err := lookupOwned(e.A)
		if err != nil {
			return fail("owned_a", err)
		}
		b, err := lookupOwned(e.B)
		if err != nil {
			return fail("owned_b", err)
		}
		metaA, okA := catalog.ReadEquipmentMeta567(env.tickets, a.Template)
		metaB, okB := catalog.ReadEquipmentMeta567(env.tickets, b.Template)
		if !okA || !okB {
			return fail("meta", nil)
		}
		if err = env.inheritCat.RequirePair(metaA, metaB); err != nil {
			return fail("pair", err)
		}
		if a.State[10]&0x1f == 0 && binary.LittleEndian.Uint32(a.State[14:]) == 0 && a.State[19] == 0 && a.State[87] == 0 {
			return fail("no_transferable", nil)
		}
		price, err := env.inheritCat.Price(e.CostItem)
		if err != nil {
			return fail("payment", err)
		}
		costs[e.CostItem] += price
		pairs = append(pairs, pair{entry: e, a: a, b: b})
	}
	var replacements []characters.InheritReplacement567
	var rows []characters.InheritResultRow567
	var materials []characters.MaterialCost567
	var goldCost uint32
	for _, p := range pairs {
		newA, err := exchangeInheritState567(p.a.State, p.b.State)
		if err != nil {
			return fail("exchange_a", err)
		}
		newB, err := exchangeInheritState567(p.b.State, p.a.State)
		if err != nil {
			return fail("exchange_b", err)
		}
		replacements = append(replacements,
			characters.InheritReplacement567{ItemID: p.a.ID, Space: p.a.Space, Slot: p.a.Slot, Template: p.a.Template, OldState: p.a.State, NewState: newA},
			characters.InheritReplacement567{ItemID: p.b.ID, Space: p.b.Space, Slot: p.b.Slot, Template: p.b.Template, OldState: p.b.State, NewState: newB},
		)
		rows = append(rows, characters.InheritResultRow567{Index: p.entry.Index, Space: p.entry.B.Space, Slot: p.entry.B.Slot, Template: p.entry.B.Template})
	}
	keys := make([]uint32, 0, len(costs))
	for k := range costs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, k := range keys {
		if k == 0 {
			goldCost = costs[k]
			continue
		}
		materials = append(materials, characters.MaterialCost567{Template: k, Count: costs[k]})
	}
	result := characters.InheritResult567{Rows: rows}
	key := featureKey567(env, "inheritance")
	res, _, err := env.store.EquipmentInherit567(context.Background(), env.role.ID, key, env.plain, replacements, goldCost, materials, result)
	if err != nil {
		return fail("commit", err)
	}
	wireRows := make([]gamewire.InheritResultItem, 0, len(res.Rows))
	for _, r := range res.Rows {
		wireRows = append(wireRows, gamewire.InheritResultItem{Index: r.Index, Item: gamewire.InheritItem{Space: r.Space, Slot: r.Slot, Template: r.Template}})
	}
	body, err := gamewire.EquipmentInheritSuccess(wireRows, 0, 0)
	if err != nil {
		return fail("encode", err)
	}
	latest, ierr := featureItems567(env)
	if ierr == nil {
		if err = refreshBagsAfter567(env, "inheritance", latest); err != nil {
			return err
		}
	}
	if err = env.send(1, 1722, body); err != nil {
		return err
	}
	env.log("inheritance_applied", map[string]any{"pairs": len(pairs), "gold": goldCost, "materials": len(materials)})
	return nil
}

// ---------------------------------------------------------------------------
// C2408 emblem disjoint
// ---------------------------------------------------------------------------

func handleEmblemDisjoint567(env compatOpEnv) error {
	if env.role == nil || env.store == nil || len(env.raw) < 13 {
		return nil
	}
	fail := func(reason string, err error) error {
		extra := map[string]any{"reason": reason}
		if err != nil {
			extra["error"] = err.Error()
		}
		env.log("emblem_disjoint_rejected", extra)
		latest, ierr := featureItems567(env)
		if ierr == nil {
			if gold, gerr := env.store.Gold(context.Background(), env.role.ID); gerr == nil {
				_ = env.send(0, 13, gamewire.MainInventorySnapshot(latest, gold))
			}
			_ = sendEmblemProgress567(env, env.role.ID)
		}
		return env.send(1, 2408, gamewire.EmblemDisjointFailure(emblemFailureCode567))
	}
	sources, err := gamewire.ParseEmblemDisjoint(env.plain)
	if err != nil {
		return fail("bad_request", err)
	}
	if env.emblemCat == nil || !env.town() {
		return fail("unavailable", nil)
	}
	items, err := featureItems567(env)
	if err != nil {
		return fail("inventory", err)
	}
	var storageSources []characters.EmblemDisjointSource567
	rewardCounts := map[uint32]uint32{}
	for _, src := range sources {
		if src.Slot < emblemSlotFirst567 || src.Slot > emblemSlotLast567 {
			return fail("slot", nil)
		}
		it, ok := findItem567(items, 0, uint16(src.Slot))
		if !ok || it.Template != src.Item || it.Quantity < src.Count {
			return fail("source", nil)
		}
		def, ok := stackDef567(env, src.Item)
		if !ok || def.Kind != "[avatar emblem]" {
			return fail("not_emblem", nil)
		}
		if src.Count > catalog.EffectiveStackLimit(def.StackLimit) && def.StackLimit != 0 {
			return fail("count", nil)
		}
		rarityTokens := catalog.SectionTokens(def.Source, "[rarity]")
		if len(rarityTokens) == 0 || rarityTokens[0].Type != 0 {
			return fail("rarity", nil)
		}
		rarity := int(rarityTokens[0].Value)
		rule, ok := env.emblemCat.DisjointRule(rarity)
		if !ok || rule.Maximum < rule.Minimum {
			return fail("rule", nil)
		}
		var total uint32
		for i := uint32(0); i < src.Count; i++ {
			total += uint32(rule.Minimum + rand.Intn(rule.Maximum-rule.Minimum+1))
		}
		rewardCounts[rule.Item] += total
		storageSources = append(storageSources, characters.EmblemDisjointSource567{Slot: src.Slot, Item: src.Item, Count: src.Count})
	}
	var rewards []characters.EmblemReward567
	for item, count := range rewardCounts {
		if count != 0 {
			rewards = append(rewards, characters.EmblemReward567{Item: item, Count: count})
		}
	}
	sort.Slice(rewards, func(i, j int) bool { return rewards[i].Item < rewards[j].Item })
	if len(rewards) == 0 || len(rewards) > 2 {
		return fail("rewards", nil)
	}
	var grants []characters.StackGrant567
	for _, r := range rewards {
		def, ok := stackDef567(env, r.Item)
		if !ok {
			return fail("reward_missing", nil)
		}
		grants = append(grants, characters.StackGrant567{Template: r.Item, Count: r.Count, StackLimit: def.StackLimit})
	}
	key := featureKey567(env, "emblem-disjoint")
	res, _, err := env.store.EmblemDisjoint567(context.Background(), env.role.ID, key, env.plain, storageSources, rewards, grants)
	if err != nil {
		return fail("commit", err)
	}
	wireRewards := make([]gamewire.EmblemReward, 0, len(res.Rewards))
	for _, r := range res.Rewards {
		wireRewards = append(wireRewards, gamewire.EmblemReward{Item: r.Item, Count: r.Count})
	}
	body, err := gamewire.EmblemDisjointSuccess(wireRewards)
	if err != nil {
		return fail("encode", err)
	}
	latest, ierr := featureItems567(env)
	if ierr == nil {
		if gold, gerr := env.store.Gold(context.Background(), env.role.ID); gerr == nil {
			if err = env.send(0, 13, gamewire.MainInventorySnapshot(latest, gold)); err != nil {
				return err
			}
		}
		if err = sendEmblemProgress567(env, env.role.ID); err != nil {
			return err
		}
	}
	if err = env.send(1, 2408, body); err != nil {
		return err
	}
	env.log("emblem_disjoint_applied", map[string]any{"sources": len(storageSources), "rewards": len(wireRewards)})
	return nil
}

// ---------------------------------------------------------------------------
// C2409 emblem upgrade
// ---------------------------------------------------------------------------

func handleEmblemUpgrade567(env compatOpEnv) error {
	if env.role == nil || env.store == nil || len(env.raw) < 13 {
		return nil
	}
	fail := func(reason string, err error) error {
		extra := map[string]any{"reason": reason}
		if err != nil {
			extra["error"] = err.Error()
		}
		env.log("emblem_upgrade_rejected", extra)
		latest, ierr := featureItems567(env)
		if ierr == nil {
			if gold, gerr := env.store.Gold(context.Background(), env.role.ID); gerr == nil {
				_ = env.send(0, 13, gamewire.MainInventorySnapshot(latest, gold))
			}
			_ = sendEmblemProgress567(env, env.role.ID)
		}
		return env.send(1, 2409, gamewire.EmblemUpgradeFailure(emblemFailureCode567))
	}
	if len(env.raw) != 45 {
		return fail("length", nil)
	}
	req, err := gamewire.ParseEmblemUpgrade(env.plain)
	if err != nil {
		return fail("bad_request", err)
	}
	if env.emblemCat == nil || !env.town() {
		return fail("unavailable", nil)
	}
	items, err := featureItems567(env)
	if err != nil {
		return fail("inventory", err)
	}
	ownedEmblem := func(slot, item uint32) (characters.Item, error) {
		if slot < emblemSlotFirst567 || slot > emblemSlotLast567 {
			return characters.Item{}, fmt.Errorf("invalid emblem compartment")
		}
		it, ok := findItem567(items, 0, uint16(slot))
		if !ok || it.Template != item || it.Quantity == 0 {
			return characters.Item{}, fmt.Errorf("emblem upgrade item is not owned at the requested address")
		}
		def, ok := stackDef567(env, item)
		if !ok || def.Kind != "[avatar emblem]" {
			return characters.Item{}, fmt.Errorf("not an emblem")
		}
		return it, nil
	}
	if _, err := ownedEmblem(req.Slot, req.Item); err != nil {
		return fail("first", err)
	}
	group, grade, ok := env.emblemCat.FindEmblem(req.Item)
	if !ok {
		return fail("group", nil)
	}
	var upgrade catalog.Emblem567Upgrade
	if req.Mode == 0 {
		upgrade, ok = env.emblemCat.NormalUpgrade(grade)
	} else {
		upgrade, ok = env.emblemCat.SpecialUpgrade(grade)
	}
	if !ok {
		return fail("upgrade_rule", nil)
	}
	if req.Mode == 1 {
		if _, err = ownedEmblem(req.SecondSlot, req.SecondItem); err != nil {
			return fail("second", err)
		}
		// Both emblems must belong to the same group and grade.
		if req.SecondSlot == req.Slot {
			if req.SecondItem != req.Item {
				return fail("second_mismatch", nil)
			}
		}
		g2, grade2, ok2 := env.emblemCat.FindEmblem(req.SecondItem)
		if !ok2 || g2.Index != group.Index || grade2 != grade {
			return fail("second_group", nil)
		}
	}
	material := upgrade.Cost
	if req.Material != upgrade.Cost.Item {
		if upgrade.Replacement == nil || req.Material != upgrade.Replacement.Item {
			return fail("material_option", nil)
		}
		material = *upgrade.Replacement
	}
	matItem, matFound := findItem567(items, 0, uint16(req.MaterialSlot))
	if req.MaterialSlot > 32767 || !matFound || matItem.Template != material.Item || matItem.Quantity < material.Count {
		return fail("material_owned", nil)
	}
	if req.MaterialSlot == req.Slot || req.Mode == 1 && req.MaterialSlot == req.SecondSlot {
		return fail("material_overlap", nil)
	}
	progress, err := env.store.EmblemUpgradeProgress567(context.Background(), env.role.ID)
	if err != nil {
		return fail("progress", err)
	}
	points := progress[grade]
	var guarantee catalog.Emblem567Guarantee
	hasGuarantee := false
	if req.Mode == 0 {
		guarantee, hasGuarantee = env.emblemCat.GuaranteeFor(grade)
		if !hasGuarantee {
			return fail("guarantee", nil)
		}
	}
	outcome := grade
	if req.Mode == 0 && points >= 100 {
		outcome = guarantee.NextGrade
	} else {
		roll := rand.Intn(10000)
		for _, chance := range upgrade.Results {
			if roll < chance.Weight {
				outcome = chance.Grade
				break
			}
			roll -= chance.Weight
		}
	}
	if outcome < grade {
		return fail("downgrade", nil)
	}
	upgraded := outcome > grade
	if req.Mode == 1 && !upgraded {
		return fail("special_non_upgrade", nil)
	}
	resultItem := req.Item
	if upgraded {
		pool := group.Grades[outcome]
		if len(pool) == 0 {
			return fail("result_pool", nil)
		}
		resultItem = pool[0]
	}
	nextPoints := -1
	if req.Mode == 0 {
		if upgraded {
			nextPoints = 0
		} else {
			add := guarantee.Points[0] + rand.Intn(guarantee.Points[1]-guarantee.Points[0]+1)
			nextPoints = points + add
			if nextPoints > 100 {
				nextPoints = 100
			}
		}
	}
	resultLimit := stackLimit567(env, resultItem)
	plan := characters.EmblemUpgradePlan567{
		Mode:            req.Mode,
		FirstSlot:       req.Slot,
		FirstItem:       req.Item,
		SecondSlot:      req.SecondSlot,
		SecondItem:      req.SecondItem,
		MaterialSlot:    req.MaterialSlot,
		MaterialItem:    material.Item,
		MaterialCount:   material.Count,
		Upgraded:        upgraded,
		OriginalItem:    req.Item,
		ResultItem:      resultItem,
		ExpectPoints:    points,
		NextPoints:      nextPoints,
		Grade:           grade,
		ResultStackItem: resultItem,
		ResultLimit:     resultLimit,
	}
	key := featureKey567(env, "emblem-upgrade")
	res, _, err := env.store.EmblemUpgrade567(context.Background(), env.role.ID, key, env.plain, plan)
	if err != nil {
		return fail("commit", err)
	}
	body, err := gamewire.EmblemUpgradeSuccess(res.Upgraded, res.Item)
	if err != nil {
		return fail("encode", err)
	}
	latest, ierr := featureItems567(env)
	if ierr == nil {
		if !res.Upgraded && req.Mode == 0 {
			// Partial refresh keeps the emblem selection state on failure.
			row := gamewire.EmptyItemRecord(uint16(req.MaterialSlot))
			if actual, ok := findItem567(latest, 0, uint16(req.MaterialSlot)); ok {
				row = gamewire.StoredItemRecord(actual)
			}
			if err = env.send(0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)); err != nil {
				return err
			}
		} else {
			if gold, gerr := env.store.Gold(context.Background(), env.role.ID); gerr == nil {
				if err = env.send(0, 13, gamewire.MainInventorySnapshot(latest, gold)); err != nil {
					return err
				}
			}
		}
		if err = sendEmblemProgress567(env, env.role.ID); err != nil {
			return err
		}
	}
	if err = env.send(1, 2409, body); err != nil {
		return err
	}
	env.log("emblem_upgrade_applied", map[string]any{"mode": req.Mode, "upgraded": res.Upgraded, "item": res.Item, "grade": grade, "outcome": outcome})
	return nil
}

// ---------------------------------------------------------------------------
// C2410/C2411 symbol emblem resonance
// ---------------------------------------------------------------------------

func advanceResonance567(cat *catalog.SymbolResonance567Catalog, symbols []byte, typ byte) {
	if typ == 4 {
		for base := byte(0); base < 4; base++ {
			if !cat.IsMax(symbols, base) {
				_ = cat.AdvanceBaseOneStep(symbols, base)
			}
		}
		return
	}
	if typ < 4 && !cat.IsMax(symbols, typ) {
		_ = cat.AdvanceBaseOneStep(symbols, typ)
	}
}

func generateResonanceCards567(cat *catalog.SymbolResonance567Catalog, symbols []byte) ([]gamewire.SymbolResonanceCard, error) {
	var weights [4]int
	total := 0
	for typ := byte(0); typ < 4; typ++ {
		if cat.IsMax(symbols, typ) {
			continue
		}
		rule, err := cat.RuleForBase(symbols, typ)
		if err != nil {
			return nil, err
		}
		weights[typ] = rule.Weight
		total += rule.Weight
	}
	if total <= 0 {
		return nil, fmt.Errorf("all symbol emblems are already maxed")
	}
	cards := make([]gamewire.SymbolResonanceCard, 10)
	for i := range cards {
		if rand.Intn(10000) < cat.MultiColorRate {
			cards[i] = gamewire.SymbolResonanceCard{SymbolType: 4, Rate: uint32(cat.MultiColorRate)}
			continue
		}
		roll := rand.Intn(total)
		picked := byte(0)
		ok := false
		for typ := byte(0); typ < 3; typ++ {
			if roll < weights[typ] {
				picked = typ
				ok = true
				break
			}
			roll -= weights[typ]
		}
		if !ok {
			picked = 3
			if weights[picked] == 0 {
				for fallback := 3; fallback >= 0; fallback-- {
					if weights[fallback] > 0 {
						picked = byte(fallback)
						break
					}
				}
			}
		}
		rate := (uint64(weights[picked])*10000 + uint64(total/2)) / uint64(total)
		cards[i] = gamewire.SymbolResonanceCard{SymbolType: picked, Rate: uint32(rate)}
	}
	return cards, nil
}

func handleSymbolResonance567(env compatOpEnv, op uint16) error {
	if env.role == nil || env.store == nil || len(env.raw) < 13 {
		return nil
	}
	fail := func(code uint16, reason string, err error) error {
		extra := map[string]any{"reason": reason, "op": op}
		if err != nil {
			extra["error"] = err.Error()
		}
		env.log("symbol_resonance_rejected", extra)
		if op == gamewire.SymbolResonanceAttemptOp {
			if latest, ierr := featureItems567(env); ierr == nil {
				if gold, gerr := env.store.Gold(context.Background(), env.role.ID); gerr == nil {
					_ = env.send(0, 13, gamewire.MainInventorySnapshot(latest, gold))
				}
				_ = sendEmblemProgress567(env, env.role.ID)
			}
		}
		return env.send(1, op, gamewire.SymbolResonanceFailure(code))
	}
	if len(env.raw) != 29 {
		return fail(emblemFailureCode567, "length", nil)
	}
	if env.resonanceCat == nil || !env.town() {
		return fail(emblemFailureCode567, "unavailable", nil)
	}
	ctx := context.Background()
	cat := env.resonanceCat
	state, err := env.store.SymbolResonance567(ctx, env.role.ID)
	if err != nil {
		return fail(emblemFailureCode567, "state", err)
	}
	symbols := env.resonanceCat.DefaultSymbols()
	if state.Exists && len(state.Symbols) == 15 {
		symbols = append([]byte(nil), state.Symbols...)
		for typ := byte(0); typ < 5; typ++ {
			if _, err := cat.ResolveSlot(symbols, typ); err != nil {
				symbols = cat.DefaultSymbols()
				break
			}
		}
	}
	symbols, err = cat.SyncMultiColor(symbols)
	if err != nil {
		return fail(emblemFailureCode567, "symbols", err)
	}
	idleBoard, err := gamewire.EncodeSymbolResonanceBoard(nil, 0, nil)
	if err != nil {
		return fail(emblemFailureCode567, "board", err)
	}
	persistedBoard := idleBoard
	stateBoardsMatch := state.Exists && state.RulesHash == cat.RulesHash && len(state.Board) == gamewire.SymbolResonanceBoardSize
	if stateBoardsMatch && state.Board[0x30] != 0 {
		if _, err := gamewire.ParseSymbolResonanceActiveCards(state.Board); err != nil {
			stateBoardsMatch = false
		}
	}
	revision := state.Revision + 1
	key := featureKey567(env, fmt.Sprintf("symbol-resonance-%d", op))

	if op == gamewire.SymbolResonanceStartOp {
		if _, err := gamewire.ParseSymbolResonanceStart(env.plain); err != nil {
			return fail(emblemFailureCode567, "bad_request", err)
		}
		var cards []gamewire.SymbolResonanceCard
		if stateBoardsMatch && state.Board[0x30] != 0 && !cat.AllBaseMaxed(symbols) {
			existing, err := gamewire.ParseSymbolResonanceActiveCards(state.Board)
			if err != nil {
				return fail(emblemFailureCode567, "board_cards", err)
			}
			allValid := true
			for _, c := range existing {
				if c.SymbolType != 4 && cat.IsMax(symbols, c.SymbolType) {
					allValid = false
					break
				}
			}
			if allValid {
				cards = existing
				persistedBoard = append([]byte(nil), state.Board...)
			}
		}
		if cards == nil {
			cards, err = generateResonanceCards567(cat, symbols)
			if err != nil {
				return fail(emblemFailureCode567, "generate", err)
			}
			persistedBoard, err = gamewire.EncodeSymbolResonanceBoard(cards, 0, nil)
			if err != nil {
				return fail(emblemFailureCode567, "encode_board", err)
			}
		}
		plan := characters.SymbolResonancePlan567{
			Expected:  toSymbolState567(state),
			Revision:  revision,
			RulesHash: cat.RulesHash,
			Symbols:   symbols,
			Board:     persistedBoard,
			WireBoard: persistedBoard,
			Response:  gamewire.SymbolResonanceSuccess(),
		}
		res, err := env.store.CommitSymbolResonance567(ctx, env.role.ID, key, env.plain, plan)
		if err != nil {
			return fail(emblemFailureCode567, "commit", err)
		}
		if err = env.send(0, 2911, mustSymbolSnapshot567(res.Board)); err != nil {
			return err
		}
		if err = env.send(1, op, res.Response); err != nil {
			return err
		}
		env.log("symbol_resonance_started", map[string]any{"replayed": res.Replayed, "revision": revision})
		return nil
	}

	// Attempt.
	req, err := gamewire.ParseSymbolResonanceAttempt(env.plain)
	if err != nil {
		return fail(emblemFailureCode567, "bad_request", err)
	}
	if !state.Exists {
		return fail(emblemFailureCode567, "not_started", nil)
	}
	if state.RulesHash != cat.RulesHash {
		return fail(emblemFailureCode567, "rules_changed", nil)
	}
	if !stateBoardsMatch || state.Board[0x30] == 0 {
		return fail(emblemFailureCode567, "inactive_board", nil)
	}
	cards, err := gamewire.ParseSymbolResonanceActiveCards(state.Board)
	if err != nil {
		return fail(emblemFailureCode567, "board_cards", err)
	}
	selectedType := cards[req.CardIndex].SymbolType
	var selectedRule catalog.SymbolResonanceLevelRule
	if selectedType == 4 {
		if cat.AllBaseMaxed(symbols) {
			return fail(emblemFailureCode567, "maxed", nil)
		}
		selectedRule, err = cat.RuleForMultiColor(symbols)
	} else {
		selectedRule, err = cat.RuleForBase(symbols, selectedType)
	}
	if err != nil {
		return fail(emblemFailureCode567, "rule", err)
	}
	if req.MaterialItemID != cat.CostItemID {
		return fail(emblemFailureCode567, "material_item", nil)
	}
	cost := selectedRule.Cost
	if selectedType == 4 {
		cost = cat.MultiColorCost
	}
	materialPlan, err := env.store.ResonanceMaterialPlan567(ctx, env.role.ID, cat.CostItemID, int(req.InventorySlot), cost)
	if err != nil {
		return fail(resonanceMaterialError567, "material", err)
	}
	var matching []int
	for i, c := range cards {
		if selectedType == 4 || c.SymbolType == selectedType || c.SymbolType == 4 {
			matching = append(matching, i)
		}
	}
	dupBonus := 0
	if selectedType < 4 && len(matching) > 1 {
		dupBonus = len(matching) * cat.DuplicateBonusRate
	}
	successRate := selectedRule.SuccessRate + dupBonus
	if successRate > 10000 {
		successRate = 10000
	}
	succeeded := rand.Intn(10000) < successRate
	var chain []int
	if succeeded {
		advanceResonance567(cat, symbols, selectedType)
		// remove the selected card index
		for i, idx := range matching {
			if idx == int(req.CardIndex) {
				matching = append(matching[:i], matching[i+1:]...)
				break
			}
		}
		for _, comboRate := range cat.ComboRates {
			if len(matching) == 0 || rand.Intn(10000) >= comboRate {
				break
			}
			pick := rand.Intn(len(matching))
			comboIndex := matching[pick]
			matching = append(matching[:pick], matching[pick+1:]...)
			chain = append(chain, comboIndex)
			comboType := cards[comboIndex].SymbolType
			if comboType == 4 {
				comboType = selectedType
			}
			advanceResonance567(cat, symbols, comboType)
		}
	}
	symbols, err = cat.SyncMultiColor(symbols)
	if err != nil {
		return fail(emblemFailureCode567, "symbols", err)
	}
	outcome := uint32(1)
	if succeeded {
		outcome = 2
		if len(chain) > 0 {
			outcome = 3
		}
	}
	settlementBoard, err := gamewire.EncodeSymbolResonanceBoard(nil, outcome, chain)
	if err != nil {
		return fail(emblemFailureCode567, "settlement_board", err)
	}
	var materials []characters.MaterialStack567
	for _, m := range materialPlan {
		materials = append(materials, characters.MaterialStack567{Slot: m.Slot, Template: m.Template, Quantity: m.Quantity})
	}
	var mail *characters.MailAttachment
	if !succeeded {
		def, ok := stackDef567(env, cat.FailReward.Item)
		if !ok {
			return fail(emblemFailureCode567, "fail_reward_missing", nil)
		}
		mail = &characters.MailAttachment{Template: cat.FailReward.Item, Count: cat.FailReward.Count, Space: 0, Kind: def.Kind, StackLimit: def.StackLimit}
	}
	plan := characters.SymbolResonancePlan567{
		Expected:  toSymbolState567(state),
		Revision:  revision,
		RulesHash: cat.RulesHash,
		Symbols:   symbols,
		Board:     idleBoard,
		WireBoard: settlementBoard,
		Materials: materials,
		Response:  gamewire.SymbolResonanceSuccess(),
		Mail:      mail,
	}
	res, err := env.store.CommitSymbolResonance567(ctx, env.role.ID, key, env.plain, plan)
	if err != nil {
		return fail(emblemFailureCode567, "commit", err)
	}
	latest, ierr := featureItems567(env)
	if ierr == nil {
		if gold, gerr := env.store.Gold(ctx, env.role.ID); gerr == nil {
			if err = env.send(0, 13, gamewire.MainInventorySnapshot(latest, gold)); err != nil {
				return err
			}
		}
		if err = sendEmblemProgress567(env, env.role.ID); err != nil {
			return err
		}
	}
	if res.MailQueued && env.mailAlarm != nil && !env.mailAlarm() {
		return fmt.Errorf("mail alarm failed")
	}
	if err = env.send(0, 2911, mustSymbolSnapshot567(res.Board)); err != nil {
		return err
	}
	if err = env.send(1, op, res.Response); err != nil {
		return err
	}
	if latest != nil && env.refreshActorDetail != nil && !env.refreshActorDetail("symbol_resonance", latest, env.role.ID, true) {
		return fmt.Errorf("actor detail refresh failed")
	}
	env.log("symbol_resonance_attempted", map[string]any{"success": succeeded, "chain": len(chain), "outcome": outcome, "mail": res.MailQueued, "replayed": res.Replayed})
	return nil
}

func toSymbolState567(st characters.SymbolResonanceState567) characters.SymbolResonanceState567 {
	return st
}

func mustSymbolSnapshot567(board []byte) []byte {
	wire, err := gamewire.SymbolResonanceSnapshot(board)
	if err != nil {
		return nil
	}
	return wire
}
