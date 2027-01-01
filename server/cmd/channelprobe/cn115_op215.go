package main

func init() { registerCn115Proto(215, cn115Op215DiamondVending) }

// cn115DiamondVendingFailure 是 DiamondVendingCn115.Failure(code) 按 8 字节对齐后的回包:
// [0, codeLo, codeHi, 0, 0, 0, 0, 0]。
func cn115DiamondVendingFailure(code uint16) []byte {
	body := make([]byte, 8)
	body[1] = byte(code)
	body[2] = byte(code >> 8)
	return body
}

// cn115Op215DiamondVending mirrors Cn115DiamondVendingHandler (C215 黑钻售币机):
// frame 必须 29B;body 由 DiamondVendingCn115.Parse 解析(machine/group/slot/count)。
// C# 任何失败(非法帧、非城镇、黑钻未激活、币种/数量/背包不符)统一回 Failure(1)。
// Go 未接黑钻会员与售币机目录,校验后按 C# 失败分支回 Failure(1)。
func cn115Op215DiamondVending(env compatOpEnv) error {
	if env.role == nil {
		return nil
	}
	if len(env.raw) != 29 {
		env.log("cn115_diamond_vending_rejected", map[string]any{"reason": "bad_frame_len", "len": len(env.raw)})
		return env.send(1, 215, cn115DiamondVendingFailure(1))
	}
	if !env.town() {
		env.log("cn115_diamond_vending_rejected", map[string]any{"reason": "not_town"})
		return env.send(1, 215, cn115DiamondVendingFailure(1))
	}
	env.log("cn115_diamond_vending_unavailable", map[string]any{"len": len(env.plain)})
	return env.send(1, 215, cn115DiamondVendingFailure(1))
}
