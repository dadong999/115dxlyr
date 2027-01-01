package main

import "encoding/binary"

func init() { registerCn115Proto(2023, cn115Op2023MonsterGrade) }

// cn115Op2023MonsterGrade mirrors Cn110MonsterGradeHandler (C2023 怪物图鉴升阶):
//
//	frame 21..77B 且 (len-13)%8==0; body 前 4 字节 i32 collection(>0)。
//	成功回 [1] 并按 8 字节对齐后下发 2200 图鉴快照;失败回 [0](对齐后 8 个零字节)。
//
// Go 未接怪物图鉴目录与存档,校验后按 C# 失败分支回 8 个零字节。
func cn115Op2023MonsterGrade(env compatOpEnv) error {
	if env.role == nil {
		return nil
	}
	if len(env.raw) < 21 || len(env.raw) > 77 || (len(env.raw)-13)%8 != 0 {
		return nil
	}
	valid := false
	if len(env.plain) >= 4 {
		collection := int32(binary.LittleEndian.Uint32(env.plain[0:4]))
		valid = collection > 0 && env.town()
	}
	env.log("cn115_monster_grade_unavailable", map[string]any{"valid": valid})
	return env.send(1, 2023, make([]byte, 8))
}
