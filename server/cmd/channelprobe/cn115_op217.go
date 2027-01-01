package main

import "encoding/binary"

func init() { registerCn115Proto(217, cn115Op217PartyDiagnostic) }

// cn115Op217PartyDiagnostic mirrors Cn115PartyDiagnosticHandler (C217):
// 客户端上报"包读取越界"诊断:body>=3B = u8 报错类别 + u16 LE 操作码。C# 只记
// WARN 日志、不回复。Go 同样只记录事件。
func cn115Op217PartyDiagnostic(env compatOpEnv) error {
	if len(env.raw) < 13 {
		return nil
	}
	if len(env.plain) >= 3 {
		env.log("cn115_packet_read_overflow_reported", map[string]any{
			"category": env.plain[0],
			"opcode":   binary.LittleEndian.Uint16(env.plain[1:3]),
			"len":      len(env.plain),
		})
		return nil
	}
	env.log("cn115_party_diagnostic", map[string]any{"op": 217, "len": len(env.plain)})
	return nil
}
