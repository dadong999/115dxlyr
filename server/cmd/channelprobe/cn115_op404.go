package main

func init() { registerCn115Proto(404, cn115Op404TitleIntoBook) }

// cn115Op404TitleIntoBook mirrors Cn115TitleWire110Handler (C404 称号入册/装备):
// C# 先解密并按 Cn115TitleBookWire.ParseMoveRequest 校验请求,校验失败只记告警、
// 不回复;成功后改写称号簿并回结果。Go 未接称号簿移动存档,校验帧长后记录事件并静默
// (与 C# 拒绝分支一致的"不回复"行为)。
func cn115Op404TitleIntoBook(env compatOpEnv) error {
	if env.role == nil || len(env.raw) < 13 {
		return nil
	}
	env.log("cn115_title_move_unavailable", map[string]any{"op": 404, "len": len(env.plain)})
	return nil
}
