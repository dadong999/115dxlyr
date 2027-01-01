package main

import (
	"encoding/binary"
)

func init() { registerCn115Proto(11, cn115Op11PartyAnswer) }

// C11 组队邀请应答(对照 Cn115PartyInvitationHandler 应答侧)。
func cn115Op11PartyAnswer(env compatOpEnv) error {
	if len(env.raw) <= 13 || env.role == nil {
		return nil
	}
	body := env.plain
	if len(body) < 3 {
		return nil
	}
	mode := body[2]
	if mode != 0 {
		env.log("cn115_party_mode_ignored", map[string]any{"mode": mode})
		return nil
	}
	if len(body) != 8 {
		return env.send(1, 11, cn115PartyFailure())
	}
	target := binary.LittleEndian.Uint16(body)
	if target == 0 || target == 0xffff {
		return env.send(1, 11, cn115PartyFailure())
	}
	// No pending invitation exists on this connection, which C# reports as
	// "No current owned invitation" and answers with the failure body.
	env.log("cn115_party_answer_unavailable", map[string]any{"target": target})
	return env.send(1, 11, cn115PartyFailure())
}
