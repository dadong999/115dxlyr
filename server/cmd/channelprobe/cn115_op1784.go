package main

import (
	"context"
	"encoding/binary"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1784, weiyangCompound) }

func weiyangCompound(env compatOpEnv) error {
	ctx := context.Background()
	if env.store == nil || env.role == nil || weiyangCatalog == nil || !env.town() || env.session == "" {
		return env.send(1, env.op, gamewire.WeiyangCraftFailure(1))
	}
	role := env.roleID()
	reject := func(reason string, extra map[string]any) error {
		if extra == nil {
			extra = map[string]any{}
		}
		extra["reason"] = reason
		env.log("weiyang_compound_reject", extra)
		return weiyangCraftFailure(env)
	}
	req, err := gamewire.ParseWeiyangCompound(env.plain)
	if err != nil {
		return reject("parse", map[string]any{"error": err.Error()})
	}
	if req.FirstSlot < 0 || req.FirstSlot >= 200 || req.SecondSlot < 0 || req.SecondSlot >= 200 || req.FirstSlot == req.SecondSlot {
		return reject("slots", nil)
	}
	first, err := weiyangLoadOdd(env, role, req.FirstSlot, req.FirstItem)
	if err != nil {
		return reject("first", map[string]any{"error": err.Error()})
	}
	second, err := weiyangLoadOdd(env, role, req.SecondSlot, req.SecondItem)
	if err != nil {
		return reject("second", map[string]any{"error": err.Error()})
	}
	if first.real != second.real {
		return reject("compartment", nil)
	}
	real := first.real

	// 消耗报价:按 (实/虚, 两件品质, 模式) 合并。
	costs, err := weiyangCatalog.CompoundQuote(real, first.meta.Rarity, second.meta.Rarity, int(req.CostMode))
	if err != nil {
		return reject("quote", map[string]any{"error": err.Error()})
	}
	var goldCost uint32
	var materialItem uint32
	var materialCount uint32
	materialRows := 0
	for _, c := range costs {
		if c.Item == 0 {
			if c.Count < 0 || goldCost+uint32(c.Count) < goldCost {
				return reject("gold", nil)
			}
			goldCost += uint32(c.Count)
			continue
		}
		materialRows++
		materialItem = c.Item
		materialCount = uint32(c.Count)
	}
	if materialRows != 1 || materialCount == 0 {
		return reject("material-plan", nil)
	}

	// 结果 trade 与品阶:按 PVF 概率表加权抽取。
	tradeWeights, ok := weiyangCatalog.Rate(real, "trade", first.trade, second.trade)
	if !ok {
		return reject("trade-rate", map[string]any{"a": first.trade, "b": second.trade})
	}
	tradeIdx, ok := weiyangWeightedPick(tradeWeights)
	if !ok {
		return reject("trade-pick", nil)
	}
	tradeNames := []string{"trade", "seal", "unseal"}
	tradeResult := tradeNames[tradeIdx]

	var outcome catalog.WeiyangOutcome
	if real {
		rarityWeights, ok := weiyangCatalog.Rate(true, "rarity", first.meta.Rarity, second.meta.Rarity)
		if !ok {
			return reject("rarity-rate", nil)
		}
		rankIdx, ok := weiyangWeightedPick(rarityWeights)
		if !ok {
			return reject("rarity-pick", nil)
		}
		found := false
		outcome, found = weiyangCatalog.RealOutcome(tradeResult, rankIdx+1)
		if !found {
			return reject("outcome", map[string]any{"trade": tradeResult, "rank": rankIdx + 1})
		}
	} else {
		candidates := weiyangCatalog.VirtualOutcomes(tradeResult)
		if len(candidates) == 0 {
			return reject("virtual-outcome", map[string]any{"trade": tradeResult})
		}
		want := len(weiyangReadOptions(first.item.State, false))
		if n := len(weiyangReadOptions(second.item.State, false)); n > want {
			want = n
		}
		if want < 1 {
			want = 1
		}
		if want > 4 {
			want = 4
		}
		chosen := false
		for _, c := range candidates {
			if c.Options == want && weiyangMountsMatch(c.Mounts, first.meta.Mounts) {
				outcome = c
				chosen = true
				break
			}
		}
		if !chosen {
			for _, c := range candidates {
				if c.Options == want {
					outcome = c
					chosen = true
					break
				}
			}
		}
		if !chosen {
			outcome = candidates[0]
		}
	}

	options := weiyangMergeOptions(
		weiyangReadOptions(first.item.State, real),
		weiyangReadOptions(second.item.State, real),
		real, outcome.Options)
	if len(options) != outcome.Options {
		return reject("options", map[string]any{"want": outcome.Options, "got": len(options)})
	}

	destSlot := req.FirstSlot
	otherSlot := req.SecondSlot
	destItem, otherItem := first.item, second.item
	if req.SecondSlot < req.FirstSlot {
		destSlot, otherSlot = req.SecondSlot, req.FirstSlot
		destItem, otherItem = second.item, first.item
	}
	newState := make([]byte, 212)
	copy(newState, destItem.State)
	binary.LittleEndian.PutUint16(newState[0:2], uint16(destSlot))
	binary.LittleEndian.PutUint32(newState[2:6], outcome.Item)
	if tradeResult == "seal" {
		newState[13] = 1
	} else {
		newState[13] = 0
	}
	weiyangApplyOptions(newState, real, options)

	debits, err := weiyangPlanDebits(env, role, req.MaterialSlot, materialItem, materialCount)
	if err != nil {
		return reject("debit", map[string]any{"error": err.Error()})
	}
	identity := weiyangIdentityCompound(req)
	commit := characters.WeiyangCommit{
		Op:      env.op,
		Session: env.session, Sequence: env.seq,
		Identity: identity,
		Response: gamewire.WeiyangCraftResult(0, destSlot),
		Writes: []characters.WeiyangWrite{
			{Before: destItem, Space: characters.WeiyangOddSpace, Slot: int16(destSlot), Template: outcome.Item, Durability: destItem.Durability, State: newState},
			{Before: otherItem, Space: characters.WeiyangOddSpace, Slot: int16(otherSlot), State: nil},
		},
		Debits:   debits,
		GoldCost: goldCost,
	}
	res, err := env.store.WeiyangCommitCraft(ctx, role, commit)
	if err != nil {
		return reject("commit", map[string]any{"error": err.Error()})
	}
	env.log("weiyang_compound_applied", map[string]any{
		"dest": destSlot, "other": otherSlot, "item": outcome.Item,
		"trade": tradeResult, "options": len(options), "gold": goldCost, "replayed": res.Replayed,
	})
	if res.Replayed {
		return env.send(1, env.op, res.Response)
	}
	return weiyangSendCraftResult(env, res.Response, commit.Writes)
}
