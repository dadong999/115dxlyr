package main

import "encoding/binary"

func init() { registerCn115Proto(408, cn115Op408ManaExtraction) }

// cn115Op408ManaExtraction mirrors Cn110ManaExtractionHandler (C408 魔法提取):
//
//	frame 必须 29B; body 16B: u8 count(@0), u16 tool(@1), u8 space(@3),
//	u16 source(@4)。合法时要求 count==1、space==0、source∈[9,32767]、
//	tool<=32767、source!=tool、在城镇。任何失败回 DisjointCn115.Failure()(16B)。
//
// Go 未接附魔师职业与提取规则(ManaExtraction),校验后按 C# 失败分支回 Failure。
func cn115Op408ManaExtraction(env compatOpEnv) error {
	if env.role == nil || len(env.raw) != 29 {
		return nil
	}
	body := env.plain
	valid := len(body) == 16
	if valid {
		count := body[0]
		tool := binary.LittleEndian.Uint16(body[1:3])
		space := body[3]
		source := binary.LittleEndian.Uint16(body[4:6])
		valid = count == 1 && space == 0 && source >= 9 && source <= 32767 && tool <= 32767 && source != tool && env.town()
	}
	env.log("cn115_mana_extraction_unavailable", map[string]any{"valid": valid})
	return env.send(1, 408, cn115DisjointFailure())
}
