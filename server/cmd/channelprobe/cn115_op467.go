package main

func init() { registerCn115Proto(467, cn115Op467ImageCommunication) }

// cn115ImageCommunicationFailure 是 ImageCommunicationCn115.Failure() 按 8 字节对齐:
// [0, 19, 0, 0, 0, 0, 0, 0]。
func cn115ImageCommunicationFailure() []byte {
	return []byte{0, 19, 0, 0, 0, 0, 0, 0}
}

// cn115Op467ImageCommunication mirrors Cn115ImageCommunicationHandler (C467 画像通信):
//
//	合法请求是 13B 空体且角色在城镇、当前有可选通信任务、金币足够。
//	其他任何情况(非法 body/场景/无任务/金币不足/状态变化)都回 Failure 并按 8B 对齐。
//
// Go 未接画像通信目录(PvfImageCommunication),按 C# 拒绝分支回 Failure。
func cn115Op467ImageCommunication(env compatOpEnv) error {
	if env.role == nil {
		return nil
	}
	reason := "no_active_communication_quest"
	if len(env.raw) != 13 {
		reason = "bad_body"
	} else if !env.town() {
		reason = "not_town"
	}
	env.log("cn115_image_communication_rejected", map[string]any{"reason": reason})
	return env.send(1, 467, cn115ImageCommunicationFailure())
}
