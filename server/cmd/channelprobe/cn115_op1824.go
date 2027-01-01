package main

import (
	"context"
	"encoding/binary"
	"math/rand"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1824, weiyangCompassFusion) }

func weiyangCompassFusion(env compatOpEnv) error {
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
		env.log("weiyang_compass_fusion_reject", extra)
		return weiyangCraftFailure(env)
	}
	req, err := gamewire.ParseWeiyangCompassFusion(env.plain)
	if err != nil {
		return reject("parse", map[string]any{"error": err.Error()})
	}
	if req.Slot < 0 || req.Slot >= 100 || req.MaterialSlot < 0 || req.MaterialSlot > 32767 {
		return reject("slot", nil)
	}
	compass, ok, err := env.store.WeiyangItemAt(ctx, role, characters.WeiyangCompassSpace, int16(req.Slot))
	if err != nil {
		return reject("load", map[string]any{"error": err.Error()})
	}
	if !ok || compass.Template != req.Item || !weiyangStateUsable(compass.State, req.Item) {
		return reject("source", nil)
	}
	if _, routed := weiyangCatalog.Routes[req.Item]; !routed {
		return reject("route", nil)
	}
	floorNum := 0
	for num, fl := range weiyangCatalog.Floors {
		for _, r := range fl.Routes {
			if r.Item == req.Item {
				floorNum = num
				break
			}
		}
		if floorNum != 0 {
			break
		}
	}
	if floorNum == 0 {
		return reject("floor", nil)
	}

	newState := make([]byte, 212)
	copy(newState, compass.State)
	binary.LittleEndian.PutUint16(newState[0:2], uint16(req.Slot))
	var consumed *characters.WeiyangItem
	var debits []characters.WeiyangDebit

	switch req.Tail {
	case 47:
		// 虚玉灌注:消耗一件虚玉(空间 47 格位 100..199),提升司南魔力与魔化数量。
		if req.MaterialSlot < 100 || req.MaterialSlot >= 200 {
			return reject("jade-slot", nil)
		}
		jade, ok, err := env.store.WeiyangItemAt(ctx, role, characters.WeiyangOddSpace, int16(req.MaterialSlot))
		if err != nil {
			return reject("jade-load", map[string]any{"error": err.Error()})
		}
		if !ok || !weiyangStateUsable(jade.State, jade.Template) {
			return reject("jade", nil)
		}
		meta, found := weiyangItemMetaOf(jade.Template)
		if !found || meta.Kind != "[odd]" {
			return reject("jade-kind", nil)
		}
		for _, m := range meta.Mounts {
			if m == catalog.WeiyangMountReal {
				return reject("jade-real", nil)
			}
		}
		power := weiyangCatalog.OddPower(jade.State)
		if power <= 0 {
			return reject("jade-power", nil)
		}
		const magicLimit = 32 * 1 // [upgrade info] 头部 (32, 1)
		current := int(binary.LittleEndian.Uint16(newState[138:140]))
		if current >= magicLimit {
			return reject("magic-full", nil)
		}
		next := current + power
		if next > magicLimit {
			next = magicLimit
		}
		binary.LittleEndian.PutUint16(newState[138:140], uint16(next))
		if newState[137] < 255 {
			newState[137]++
		}
		consumed = &jade
	case 0:
		// 材料重铸:消耗 1 个合成材料(主背包堆叠格),重掷司南词条。
		items, ierr := env.store.Items(ctx, role)
		if ierr != nil {
			return reject("material-load", map[string]any{"error": ierr.Error()})
		}
		var matTemplate uint32
		for _, it := range items {
			if it.Space == 0 && int32(it.Slot) == req.MaterialSlot && it.Quantity > 0 {
				matTemplate = it.Template
				break
			}
		}
		if matTemplate == 0 {
			return reject("material", nil)
		}
		isFusionMaterial := false
		for _, it := range weiyangCatalog.FusionMaterials {
			if it == matTemplate {
				isFusionMaterial = true
				break
			}
		}
		if !isFusionMaterial {
			return reject("material-kind", map[string]any{"item": matTemplate})
		}
		// 重掷:在已允许的追加词条里补一个词条(词条满 8 个时替换最后一个)。
		pool := weiyangCatalog.SingleAdditionalOptions
		if len(pool) == 0 {
			pool = weiyangCatalog.PartyAdditionalOptions
		}
		if len(pool) > 0 {
			pick := pool[rand.Intn(len(pool))]
			filled := 0
			for i := 0; i < 8; i++ {
				if newState[128+i] != 0 {
					filled++
				}
			}
			if filled >= 8 {
				newState[128+7] = pick
			} else {
				newState[128+filled] = pick
			}
		}
		debits = append(debits, characters.WeiyangDebit{Space: 0, Slot: int16(req.MaterialSlot), Template: matTemplate, Count: 1})
	default:
		return reject("tail", map[string]any{"tail": req.Tail})
	}

	identityReq := req
	identityReq.Prefix = 0
	commit := characters.WeiyangCommit{
		Op:      env.op,
		Session: env.session, Sequence: env.seq,
		Identity: gamewire.BuildWeiyangCompassFusion(identityReq),
		Response: gamewire.WeiyangCraftResult(0, req.Slot),
		Writes: []characters.WeiyangWrite{
			{Before: compass, Space: characters.WeiyangCompassSpace, Slot: int16(req.Slot), Template: req.Item, Durability: compass.Durability, State: newState},
		},
		Debits: debits,
	}
	if consumed != nil {
		commit.Writes = append(commit.Writes, characters.WeiyangWrite{Before: *consumed, Space: consumed.Space, Slot: consumed.Slot})
	}
	res, err := env.store.WeiyangCommitCraft(ctx, role, commit)
	if err != nil {
		return reject("commit", map[string]any{"error": err.Error()})
	}
	env.log("weiyang_compass_fusion_applied", map[string]any{
		"slot": req.Slot, "item": req.Item, "tail": req.Tail, "replayed": res.Replayed,
	})
	if res.Replayed {
		return env.send(1, env.op, res.Response)
	}
	return weiyangSendCraftResult(env, res.Response, commit.Writes)
}
