package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// This file holds the CN115 handlers whose gameplay needs persistence beyond a
// compat-state blob: C972 gold carry, C1015/C1016/C1017 collect box and
// C236/C240 expert machine maintenance. Each mirrors the C# handler named in
// its comment, including the cases where C# answers a failure body or stays
// silent.

// cn115Catalogs carries the PVF catalogs the handlers in this file need.
type cn115Catalogs struct {
	collectBox    *catalog.CollectBoxCatalog
	expertMachine *catalog.ExpertMachineCatalog
}

// ---------------------------------------------------------------------------
// C972 gold carry (Cn110GoldCarry)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// C1015/C1016/C1017 collect box (Cn115CollectBoxHandler)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// C236/C240 expert machine (Cn110ExpertMachineHandler)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// shared helpers
// ---------------------------------------------------------------------------

// cn115Pad8 mirrors SkillLearningCn115.Pad(body, 8).
func cn115Pad8(body []byte) []byte {
	size := (len(body) + 7) / 8 * 8
	if size == len(body) {
		return body
	}
	out := make([]byte, size)
	copy(out, body)
	return out
}

// cn115PushBags mirrors inventory.SendBagsAsync: the main inventory snapshot.
func cn115PushBags(env compatOpEnv) error {
	ctx := context.Background()
	items, err := env.store.Items(ctx, env.roleID())
	if err != nil {
		return nil
	}
	gold, err := env.store.Gold(ctx, env.roleID())
	if err != nil {
		return nil
	}
	return env.send(0, 13, gamewire.MainInventorySnapshot(items, gold))
}

func containsUint32(list []uint32, v uint32) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

var _ = fmt.Sprintf

// cn115ExpertMachineSuccess mirrors Cn110ExpertMachineHandler.Success: 9 bytes
// for the repair reply and 13 for the upgrade reply.
func cn115ExpertMachineSuccess(op uint16, gold uint32, after characters.ExpertMachineState) []byte {
	size := 13
	if op == 236 {
		size = 9
	}
	body := make([]byte, size)
	body[0] = 1
	binary.LittleEndian.PutUint32(body[1:], gold)
	if op == 236 {
		binary.LittleEndian.PutUint32(body[5:], after.Endurance)
		return body
	}
	binary.LittleEndian.PutUint32(body[5:], after.MachineLevel)
	binary.LittleEndian.PutUint32(body[9:], after.Endurance)
	return body
}

// cn115ExpertMachineFailure mirrors Cn110ExpertMachineHandler.Failure.
func cn115ExpertMachineFailure(code uint16) []byte {
	body := make([]byte, 3)
	binary.LittleEndian.PutUint16(body[1:], code)
	return body
}

// cn115ExpertMachineState mirrors Cn110ExpertJobs.SendAsync: the saved expert
// module is pushed again as N205 after a committed maintenance.
func cn115ExpertMachineState(env compatOpEnv) error {
	state, err := env.store.ExpertJob(context.Background(), env.roleID())
	if err != nil || state.Type == 0 {
		return nil
	}
	state.Level, state.Endurance = env.machineLevel(), env.machineEndurance()
	info, err := gamewire.ExpertJobInfo(state)
	if err != nil {
		return nil
	}
	return env.send(0, 205, cn115Pad8(info))
}

// cn115CollectBoxTarget 解析并校验收集盒请求(各 1015-1018 协议共用)。
func cn115CollectBoxTarget(env compatOpEnv, cats cn115Catalogs) (int, catalog.CollectBoxInfo, string, bool) {
	if len(env.raw) < 21 || env.role == nil || env.store == nil || cats.collectBox == nil {
		return 0, catalog.CollectBoxInfo{}, "", false
	}
	boxIndex := 0
	if len(env.plain) > 0 {
		boxIndex = int(env.plain[0])
	}
	box, ok := cats.collectBox.Find(boxIndex)
	if !ok {
		env.log("cn115_collect_box_invalid", map[string]any{"box": boxIndex})
		return 0, catalog.CollectBoxInfo{}, "", false
	}
	account := env.account()
	if account == "" {
		return 0, catalog.CollectBoxInfo{}, "", false
	}
	return boxIndex, box, account, true
}

// cn115CollectBoxAdd mirrors AddAsync: the source stack must hold the item with
// a 212-byte state, one bead leaves it and is registered in the first free box
// slot. Every rejection is logged and dropped without a reply.
func cn115CollectBoxAdd(env compatOpEnv, cats cn115Catalogs, account string, boxIndex int, box catalog.CollectBoxInfo) error {
	body := env.plain
	if len(body) < 8 {
		return nil
	}
	sourceSpace := int(body[1])
	sourceSlot := binary.LittleEndian.Uint16(body[2:])
	item := binary.LittleEndian.Uint32(body[4:])
	ctx := context.Background()

	slot, err := env.store.AddCollectBox(ctx, account, env.roleID(), boxIndex, sourceSpace, sourceSlot, item,
		box.Items, len(box.Items))
	if err != nil {
		env.log("cn115_collect_box_add_rejected", map[string]any{
			"box": boxIndex, "item": item, "space": sourceSpace, "slot": sourceSlot, "error": err.Error()})
		return nil
	}
	env.log("cn115_collect_box_add", map[string]any{"box": boxIndex, "slot": slot, "item": item})
	if err := cn115PushBags(env); err != nil {
		return err
	}
	return cn115CollectBoxStates(env, cats, account, boxIndex)
}

// cn115CollectBoxRemove mirrors RemoveAsync: the registered bead returns to the
// first free bag slot with a stack of one. A missing registration or a full bag
// is logged and dropped.
func cn115CollectBoxRemove(env compatOpEnv, cats cn115Catalogs, account string, boxIndex int) error {
	body := env.plain
	if len(body) < 5 {
		return nil
	}
	item := binary.LittleEndian.Uint32(body[1:])
	ctx := context.Background()
	bagSlot, boxSlot, err := env.store.RemoveCollectBox(ctx, account, env.roleID(), boxIndex, item)
	if err != nil {
		env.log("cn115_collect_box_remove_rejected", map[string]any{
			"box": boxIndex, "item": item, "error": err.Error()})
		return nil
	}
	env.log("cn115_collect_box_remove", map[string]any{
		"box": boxIndex, "slot": boxSlot, "item": item, "bag_slot": bagSlot})
	if err := cn115PushBags(env); err != nil {
		return err
	}
	return cn115CollectBoxStates(env, cats, account, boxIndex)
}

// cn115CollectBoxStates mirrors SendStatesAsync. Every known box is pushed as a
// class-0 C1018 frame, and the selected box must be sent LAST: the client
// applies each state to its own live selection, so sending it earlier makes
// every tab appear to be a different box.
func cn115CollectBoxStates(env compatOpEnv, cats cn115Catalogs, account string, selected int) error {
	if cats.collectBox == nil {
		return nil
	}
	rows, err := env.store.CollectBoxRows(context.Background(), account)
	if err != nil {
		return nil
	}
	now := time.Now()
	for _, box := range cats.collectBox.Boxes {
		registered := make([]uint32, 0, len(rows))
		seen := map[uint32]bool{}
		for _, r := range rows {
			if r.Box != box.Index || seen[r.Item] {
				continue
			}
			if !containsUint32(box.Items, r.Item) {
				continue
			}
			seen[r.Item] = true
			registered = append(registered, r.Item)
			if len(registered) == 255 {
				break
			}
		}
		body := make([]byte, 8+len(registered)*4)
		body[0] = byte(box.Index)
		if box.Index == selected {
			body[1] = 1
		}
		if box.HasBase {
			if sec := int64(box.BaseExpiry.Sub(now).Seconds()); sec > 0 {
				binary.LittleEndian.PutUint32(body[2:], uint32(sec))
			}
		} else {
			body[6] = 1
		}
		body[7] = byte(len(registered))
		for i, item := range registered {
			binary.LittleEndian.PutUint32(body[8+i*4:], item)
		}
		if err := env.send(0, 1018, body); err != nil {
			return err
		}
	}
	if selected == 0 {
		none := make([]byte, 8)
		none[1] = 1
		return env.send(0, 1018, none)
	}
	return nil
}

// cn115CollectBoxRestore mirrors RestoreAsync: the saved selection and all box
// states are pushed right after character login, otherwise the client always
// opens the last box even though the beads are still registered.
func cn115CollectBoxRestore(env compatOpEnv, cats cn115Catalogs) error {
	if env.store == nil || env.role == nil || cats.collectBox == nil {
		return nil
	}
	account := env.account()
	if account == "" {
		return nil
	}
	selected, err := env.store.CollectBoxSelection(context.Background(), account, cats.collectBox.MinIndex())
	if err != nil {
		return nil
	}
	return cn115CollectBoxStates(env, cats, account, selected)
}
