package main

import (
	"context"
	"encoding/binary"
)

func init() { registerCn115Proto(1917, dnlClosetWear) }

// dnlClosetWear mirrors Cn115DnlClosetHandler (C1917):u32 npcId + u8 outfit。
// 校验 NPC 属于衣柜三位之一且 outfit 已解锁(0=默认装),保存后推 NPC 列表;无应答。
func dnlClosetWear(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 18 || len(env.plain) < 5 {
		return nil
	}
	npcID := binary.LittleEndian.Uint32(env.plain[0:4])
	outfit := env.plain[4]
	ok, err := env.store.DnlClosetSetWearing(context.Background(), env.role.ID, npcID, outfit)
	if err != nil {
		env.log("dnl_closet_error", map[string]any{"error": err.Error()})
		return nil
	}
	env.log("dnl_closet_wear", map[string]any{"npc": npcID, "outfit": outfit, "ok": ok})
	if !ok {
		return nil
	}
	return dnlSendNpcList(env)
}
