package main

import (
	"context"
	"encoding/binary"
)

func init() { registerCn115Proto(1928, dnlTutorialSave) }

// dnlTutorialSave mirrors Cn115DnlTutorialSaveHandler (C1928):u32 step + u32 sub。
// sub >= 1e8 表示与访客交互(step=1 首次问候);否则保存教程进度(只升不降),
// 然后推 CN2084 当日访客;step>=6 时再推一次 NPC 列表让阿伊进度 59 生效。
func dnlTutorialSave(env compatOpEnv) error {
	if !dnlReady(env) {
		return nil
	}
	if len(env.raw) != 21 {
		env.log("dnl_tutorial_unexpected_length", map[string]any{"frame_bytes": len(env.raw)})
		return nil
	}
	if len(env.plain) < 8 {
		return nil
	}
	step := binary.LittleEndian.Uint32(env.plain[0:4])
	sub := binary.LittleEndian.Uint32(env.plain[4:8])
	ctx := context.Background()
	if sub >= 100000000 {
		env.log("dnl_visitor_interact", map[string]any{"interact_type": step, "npc": sub})
		// C# step==1 时尝试发放首次问候礼盒,见访客礼盒批次。
	} else {
		saved, err := env.store.DnlSaveTutorialStep(ctx, env.role.ID, step, sub)
		if err != nil {
			env.log("dnl_tutorial_save_error", map[string]any{"error": err.Error()})
			return nil
		}
		env.log("dnl_tutorial_saved", map[string]any{"step": step, "sub": sub, "saved": saved})
	}
	if err := dnlSendDailyVisitor(env); err != nil {
		return err
	}
	if state, err := env.store.DnlState(ctx, env.role.ID); err == nil && state.TutorialStep >= 6 {
		return dnlSendNpcList(env)
	}
	return nil
}
