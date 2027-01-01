package main

import (
	"context"
	"encoding/binary"
)

func init() { registerCn115Proto(1908, dnlNpcGreeting) }

// dnlNpcGreeting mirrors Cn115DnlNpcGreetingHandler (C1908):u32 npcId + u32 progress,
// 保存最大进度,回 ACK {1},再推 NPC 列表(2074 + 2075)。
// 首次问候访客礼盒(C# TryGiveVisitorFirstGreetingGiftAsync)待访客礼盒批次补齐。
func dnlNpcGreeting(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 21 || len(env.plain) < 8 {
		return nil
	}
	npcID := binary.LittleEndian.Uint32(env.plain[0:4])
	progress := binary.LittleEndian.Uint32(env.plain[4:8])
	changed, err := env.store.DnlSaveDialogueProgress(context.Background(), env.role.ID, npcID, progress)
	if err != nil {
		env.log("dnl_npc_greeting_error", map[string]any{"error": err.Error()})
		return nil
	}
	env.log("dnl_npc_greeting", map[string]any{"npc": npcID, "progress": progress, "saved": changed})
	if err = env.send(1, 1908, []byte{1}); err != nil {
		return err
	}
	return dnlSendNpcList(env)
}
