package main

import "encoding/binary"

func init() { registerCn115Proto(1984, cn115Op1984Achievements) }

// cn115Op1984Achievements mirrors Cn115Achievements.Request (C1984 成就铭牌设置):
//
//	frame 17B; body 为 i32 铭牌值(-1 清除,或 CN reputation.cos 允许的值)。
//	合法时先写账号设置并回 N2168 快照,再原样回 C1984 的 body,
//	最后补发一次 N2 外观刷新;铭牌值非法/角色不属于账号时静默。
func cn115Op1984Achievements(env compatOpEnv) error {
	if env.role == nil || len(env.raw) != 17 || len(env.plain) != 4 {
		return nil
	}
	value := int(int32(binary.LittleEndian.Uint32(env.plain[0:4])))
	sent, err := sendAchievementSnapshot(env, 0, 0, &value)
	if err != nil {
		return err
	}
	if !sent {
		env.log("cn115_achievements_rejected", map[string]any{"op": 1984, "reputation": value})
		return nil
	}
	if err = env.send(1, 1984, env.plain); err != nil {
		return err
	}
	if err = refreshAchievementAppearance(env); err != nil {
		return err
	}
	env.log("cn115_achievements_1984", map[string]any{"reputation": value})
	return nil
}
