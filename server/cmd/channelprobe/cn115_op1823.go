package main

import (
	"context"
	"encoding/binary"
	"math/rand"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1823, weiyangCompassCompound) }

func weiyangCompassCompound(env compatOpEnv) error {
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
		env.log("weiyang_compass_compound_reject", extra)
		return weiyangCraftFailure(env)
	}
	req, err := gamewire.ParseWeiyangCompassCompound(env.plain)
	if err != nil {
		return reject("parse", map[string]any{"error": err.Error()})
	}
	type input struct {
		item  characters.WeiyangItem
		floor int
	}
	inputs := make([]input, 0, 4)
	seen := map[int32]bool{}
	floorNumber := 0
	for _, in := range req.Inputs {
		if in.Slot < 0 || in.Slot >= 100 || seen[in.Slot] {
			return reject("slot", map[string]any{"slot": in.Slot})
		}
		seen[in.Slot] = true
		item, ok, err := env.store.WeiyangItemAt(ctx, role, characters.WeiyangCompassSpace, int16(in.Slot))
		if err != nil {
			return reject("load", map[string]any{"error": err.Error()})
		}
		if !ok || item.Template != in.Item || !weiyangStateUsable(item.State, in.Item) {
			return reject("source", map[string]any{"slot": in.Slot})
		}
		if _, routed := weiyangCatalog.Routes[in.Item]; !routed {
			return reject("route", map[string]any{"item": in.Item})
		}
		f := 0
		for num, fl := range weiyangCatalog.Floors {
			found := false
			for _, r := range fl.Routes {
				if r.Item == in.Item {
					f = num
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if f == 0 {
			return reject("floor", map[string]any{"item": in.Item})
		}
		if floorNumber == 0 {
			floorNumber = f
		} else if floorNumber != f {
			return reject("floor-mismatch", map[string]any{"floor": floorNumber, "other": f})
		}
		inputs = append(inputs, input{item: item, floor: f})
	}
	targetFloorNum := floorNumber + 1
	targetFloor, ok := weiyangCatalog.Floors[targetFloorNum]
	if !ok || len(targetFloor.Routes) == 0 {
		return reject("target-floor", map[string]any{"floor": targetFloorNum})
	}
	// 目标司南:从目标楼层路线里随机取一个。
	outRoute := targetFloor.Routes[rand.Intn(len(targetFloor.Routes))]

	// 选项:合并四个输入司南的 8 字节选项,按目标楼层 [option count] 截断。
	mergedOpts := make([]byte, 0, 8)
	seenOpt := map[byte]bool{}
	for _, in := range inputs {
		for i := 0; i < 8; i++ {
			id := in.item.State[128+i]
			if id == 0 || seenOpt[id] {
				continue
			}
			seenOpt[id] = true
			mergedOpts = append(mergedOpts, id)
		}
	}
	optionCount := targetFloor.OptionCount
	if optionCount < 0 {
		optionCount = 0
	}
	if optionCount > 8 {
		optionCount = 8
	}
	if len(mergedOpts) > optionCount {
		mergedOpts = mergedOpts[:optionCount]
	}
	newState := make([]byte, 212)
	binary.LittleEndian.PutUint16(newState[0:2], uint16(req.Inputs[0].Slot))
	binary.LittleEndian.PutUint32(newState[2:6], outRoute.Item)
	binary.LittleEndian.PutUint32(newState[6:10], 1) // quality
	for i := 0; i < 8; i++ {
		if i < len(mergedOpts) {
			newState[128+i] = mergedOpts[i]
		}
	}
	// 目的地:四个输入格位里最小的那个。
	destSlot := req.Inputs[0].Slot
	destIdx := 0
	for i := 1; i < 4; i++ {
		if req.Inputs[i].Slot < destSlot {
			destSlot = req.Inputs[i].Slot
			destIdx = i
		}
	}
	binary.LittleEndian.PutUint16(newState[0:2], uint16(destSlot))
	writes := []characters.WeiyangWrite{
		{Before: inputs[destIdx].item, Space: characters.WeiyangCompassSpace, Slot: int16(destSlot), Template: outRoute.Item, State: newState},
	}
	for i, in := range req.Inputs {
		if i == destIdx {
			continue
		}
		writes = append(writes, characters.WeiyangWrite{Before: inputs[i].item, Space: characters.WeiyangCompassSpace, Slot: int16(in.Slot), State: nil})
	}
	goldCost := uint32(targetFloorNum) * 10000
	identityReq := req
	identityReq.Prefix = 0
	commit := characters.WeiyangCommit{
		Op:      env.op,
		Session: env.session, Sequence: env.seq,
		Identity: gamewire.BuildWeiyangCompassCompound(identityReq),
		Response: gamewire.WeiyangCraftResult(0, destSlot),
		Writes:   writes,
		GoldCost: goldCost,
	}
	res, err := env.store.WeiyangCommitCraft(ctx, role, commit)
	if err != nil {
		return reject("commit", map[string]any{"error": err.Error()})
	}
	env.log("weiyang_compass_compound_applied", map[string]any{
		"floor": targetFloorNum, "item": outRoute.Item, "dest": destSlot, "options": len(mergedOpts), "replayed": res.Replayed,
	})
	if res.Replayed {
		return env.send(1, env.op, res.Response)
	}
	return weiyangSendCraftResult(env, res.Response, commit.Writes)
}
