package main

import (
	"context"
	"encoding/binary"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1783, cn115Op1783WeiyangCompassAction) }

// cn115WeiyangRejectionCode 对照 C# config/weiyang-protocol.json 的 rejectionCode=1。
const cn115WeiyangRejectionCode uint16 = 1

// cn115Op1783WeiyangCompassAction mirrors Cn115QuestAdventure.HandleWeiyang (C1783 司南动作):
//
//	frame 必须 21B; body 6 或 8B: u8 prefix, s8 mode(0..2), i32 slot(@2)。
//	  mode 0 选择司南: 必须持有 space48 对应格位的司南 → 记住选择,C1783 回
//	          WeiyangCompassResult(0,0,slot),并下发 cat0 2043 选择状态(12 个零字节);
//	  mode 1 取消选择: 清空选择,回 WeiyangCompassResult(0,1,slot);
//	  mode 2 带已选司南进入未央幻境: C# 走 _weiyang.Prepare/Begin + SendWeiyangEntry
//	          (23/26 网关 + 27 + 14 移除司南 + 1918 运行态 + 28 + 29 房间 + 1783 结果 + 3)。
//	          Go 未接入未央幻境副本运行器,按 C# 拒绝分支回 WeiyangFailure(1)。
//
// 失败统一回 WeiyangFailure(RejectionCode=1): 3 字节 [0, lo, hi]。
func cn115Op1783WeiyangCompassAction(env compatOpEnv) error {
	if env.role == nil || env.store == nil || len(env.raw) != 21 {
		return nil
	}
	req, err := gamewire.ParseWeiyangCompassAction(env.plain)
	if err != nil {
		env.log("cn115_weiyang_compass_rejected", map[string]any{"reason": "bad_request"})
		return nil
	}
	ctx := context.Background()
	role := env.role.ID
	switch req.Mode {
	case 0:
		if !env.town() {
			env.log("cn115_weiyang_compass_rejected", map[string]any{"mode": 0, "slot": req.Slot, "reason": "active_run"})
			return env.send(1, 1783, gamewire.WeiyangCompassFailure(cn115WeiyangRejectionCode))
		}
		if req.Slot < 0 || req.Slot > 99 {
			env.log("cn115_weiyang_compass_rejected", map[string]any{"mode": 0, "slot": req.Slot, "reason": "slot_out_of_range"})
			return env.send(1, 1783, gamewire.WeiyangCompassFailure(cn115WeiyangRejectionCode))
		}
		if _, ok, err := env.store.WeiyangItemAt(ctx, role, characters.WeiyangCompassSpace, int16(req.Slot)); err != nil || !ok {
			env.log("cn115_weiyang_compass_rejected", map[string]any{"mode": 0, "slot": req.Slot, "reason": "compass_missing"})
			return env.send(1, 1783, gamewire.WeiyangCompassFailure(cn115WeiyangRejectionCode))
		}
		var sel [4]byte
		binary.LittleEndian.PutUint32(sel[:], uint32(req.Slot))
		if err := env.store.CompatWrite(ctx, role, "weiyang.selected_compass", sel[:]); err != nil {
			env.log("cn115_weiyang_compass_save_error", map[string]any{"error": err.Error()})
		}
		if err := env.send(1, 1783, gamewire.WeiyangCompassResult(0, 0, req.Slot)); err != nil {
			return err
		}
		// cat0 2043 SelectionState(0,0,0,0): 12 个零字节。
		return env.send(0, 2043, make([]byte, 12))
	case 1:
		// value 列是 NOT NULL,清空选择要删行(写 nil 会被 SQLite 拒绝)。
		_ = env.store.CompatDelete(ctx, role, "weiyang.selected_compass")
		env.log("cn115_weiyang_compass_cleared", map[string]any{"role": role})
		return env.send(1, 1783, gamewire.WeiyangCompassResult(0, 1, req.Slot))
	default:
		// mode 2: 进入未央幻境需要 C# Cn115WeiyangRuntime.Prepare/Begin 整套副本运行器。
		env.log("cn115_weiyang_entry_unavailable", map[string]any{"slot": req.Slot, "reason": "dungeon_runtime_missing"})
		return env.send(1, 1783, gamewire.WeiyangCompassFailure(cn115WeiyangRejectionCode))
	}
}
