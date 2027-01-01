package main

func init() { registerCn115Proto(960, cn115Op960PartyDiagnostic) }

// cn115Op960PartyDiagnostic mirrors Cn115PartyDiagnosticHandler (C960):
// 队伍诊断上报,C# 只记日志、不回复。Go 同样只记录事件。
func cn115Op960PartyDiagnostic(env compatOpEnv) error {
	if len(env.raw) < 13 {
		return nil
	}
	env.log("cn115_party_diagnostic", map[string]any{"op": 960, "len": len(env.plain)})
	return nil
}
