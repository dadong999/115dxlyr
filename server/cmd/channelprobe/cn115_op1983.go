package main

import "encoding/binary"

func init() { registerCn115Proto(1983, cn115Op1983Achievements) }

// cn115Op1983Achievements mirrors Cn115Achievements.Request (C1983 成就面板查询/领取):
//
//	frame 29B; body: i32 kind(@0, 1 领取分类 或 2 领取单个成就), i32 arg(@4),
//	body[8:] 必须全零; 合法时回 N2168 快照(1983 没有 ACK),快照为空时静默。
func cn115Op1983Achievements(env compatOpEnv) error {
	if env.role == nil || len(env.raw) != 29 {
		return nil
	}
	body := env.plain
	valid := len(body) >= 8
	if valid {
		kind := int(int32(binary.LittleEndian.Uint32(body[0:4])))
		valid = kind == 1 || kind == 2
		for _, b := range body[8:] {
			if b != 0 {
				valid = false
				break
			}
		}
	}
	if !valid {
		env.log("cn115_achievements_rejected", map[string]any{"op": 1983, "len": len(body)})
		return nil
	}
	kind := int(int32(binary.LittleEndian.Uint32(body[0:4])))
	arg := int(int32(binary.LittleEndian.Uint32(body[4:8])))
	sent, err := sendAchievementSnapshot(env, kind, arg, nil)
	if err != nil {
		return err
	}
	env.log("cn115_achievements_1983", map[string]any{"kind": kind, "arg": arg, "sent": sent})
	return nil
}
