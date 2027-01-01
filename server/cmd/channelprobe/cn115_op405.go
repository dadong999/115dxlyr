package main

func init() { registerCn115Proto(405, cn115Op405TitleOutOfBook) }

// cn115Op405TitleOutOfBook mirrors Cn115TitleWire110Handler (C405 称号出册/卸下):
// 与 C404 共用 Cn115TitleWire110Handler,只是方向相反。Go 未接称号簿移动存档,
// 记录事件后按 C# 拒绝分支静默。
func cn115Op405TitleOutOfBook(env compatOpEnv) error {
	if env.role == nil || len(env.raw) < 13 {
		return nil
	}
	env.log("cn115_title_move_unavailable", map[string]any{"op": 405, "len": len(env.plain)})
	return nil
}
