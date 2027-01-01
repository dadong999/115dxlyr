package main

import (
	"context"
	"encoding/binary"
	"math/rand"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1785, weiyangSealing) }

func weiyangSealing(env compatOpEnv) error {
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
		env.log("weiyang_sealing_reject", extra)
		return weiyangCraftFailure(env)
	}
	req, err := gamewire.ParseWeiyangSealing(env.plain)
	if err != nil {
		return reject("parse", map[string]any{"error": err.Error()})
	}
	if req.Slot < 0 || req.Slot >= 200 {
		return reject("slot", nil)
	}
	source, ok, err := env.store.WeiyangItemAt(ctx, role, characters.WeiyangOddSpace, int16(req.Slot))
	if err != nil {
		return reject("load", map[string]any{"error": err.Error()})
	}
	if !ok || source.Template != req.Item || !weiyangStateUsable(source.State, req.Item) {
		return reject("source", nil)
	}
	if source.State[13] != 0 {
		return reject("already-sealed", nil)
	}
	meta, found := weiyangItemMetaOf(req.Item)
	if !found || meta.Kind != "[odd]" || meta.Attach != "[sealing]" {
		return reject("attach", nil)
	}
	real := req.Slot < 100
	if real != (len(meta.Mounts) == 1 && meta.Mounts[0] == catalog.WeiyangMountReal) {
		return reject("compartment", nil)
	}
	options := weiyangReadOptions(source.State, real)
	if len(options) == 0 {
		return reject("options-empty", nil)
	}
	quote, err := weiyangCatalog.SealingQuote(options, real)
	if err != nil {
		return reject("quote", map[string]any{"error": err.Error()})
	}
	// 候选封印产物: trade=seal、词条数一致、插槽颜色一致。
	var pool []catalog.WeiyangOutcome
	if real {
		pool = weiyangCatalog.OutcomesReal
	} else {
		pool = weiyangCatalog.OutcomesVirtual
	}
	var candidates []catalog.WeiyangOutcome
	for _, o := range pool {
		if o.Trade != "seal" || o.Options != len(options) {
			continue
		}
		if !weiyangMountsMatch(o.Mounts, meta.Mounts) {
			continue
		}
		candidates = append(candidates, o)
	}
	if len(candidates) == 0 {
		return reject("candidates", map[string]any{"options": len(options)})
	}
	selected := candidates[rand.Intn(len(candidates))]
	newState := make([]byte, 212)
	copy(newState, source.State)
	binary.LittleEndian.PutUint16(newState[0:2], uint16(req.Slot))
	binary.LittleEndian.PutUint32(newState[2:6], selected.Item)
	newState[13] = 1

	debits, err := weiyangPlanDebits(env, role, req.MaterialSlot, quote.Item, uint32(quote.Count))
	if err != nil {
		return reject("debit", map[string]any{"error": err.Error()})
	}
	identityReq := req
	identityReq.Prefix = 0
	commit := characters.WeiyangCommit{
		Op:      env.op,
		Session: env.session, Sequence: env.seq,
		Identity: gamewire.BuildWeiyangSealing(identityReq),
		Response: gamewire.WeiyangCraftResult(0, req.Slot),
		Writes: []characters.WeiyangWrite{
			{Before: source, Space: characters.WeiyangOddSpace, Slot: int16(req.Slot), Template: selected.Item, Durability: source.Durability, State: newState},
		},
		Debits: debits,
	}
	res, err := env.store.WeiyangCommitCraft(ctx, role, commit)
	if err != nil {
		return reject("commit", map[string]any{"error": err.Error()})
	}
	env.log("weiyang_sealing_applied", map[string]any{"slot": req.Slot, "item": selected.Item, "replayed": res.Replayed})
	if res.Replayed {
		return env.send(1, env.op, res.Response)
	}
	return weiyangSendCraftResult(env, res.Response, commit.Writes)
}
