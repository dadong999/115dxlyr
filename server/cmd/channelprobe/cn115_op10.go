package main

import (
	"encoding/binary"
)

const cn115PartyFailureCode uint16 = 19

func init() { registerCn115Proto(10, cn115Op10PartyInvite) }

// C10 组队邀请(对照 Cn115PartyInvitationHandler 邀请侧)。
func cn115Op10PartyInvite(env compatOpEnv) error {
	if len(env.raw) <= 13 || env.role == nil {
		return nil
	}
	body := env.plain
	if len(body) < 3 {
		return nil
	}
	mode := body[2]
	switch {
	case mode == 0x0f:
		if len(body) < 13 {
			return env.send(1, 10, cn115PartyFailure())
		}
		target := binary.LittleEndian.Uint16(body)
		flag := binary.LittleEndian.Uint32(body[3:])
		if target == 0 || target == 0xffff || flag > 1 {
			return env.send(1, 10, cn115PartyFailure())
		}
		env.log("cn115_party_popup_unavailable", map[string]any{"target": target, "flag": flag})
		return env.send(1, 10, cn115PartyFailure())
	case mode == 0:
		if len(body) != 16 && len(body) != 20 {
			return env.send(1, 10, cn115PartyFailure())
		}
		if len(body) == 20 {
			for _, b := range body[17:] {
				if b != 0 {
					return env.send(1, 10, cn115PartyFailure())
				}
			}
		}
		target := binary.LittleEndian.Uint16(body)
		if target == 0 || target == 0xffff {
			return env.send(1, 10, cn115PartyFailure())
		}
		env.log("cn115_party_invite_unavailable", map[string]any{"target": target})
		return env.send(1, 10, cn115PartyFailure())
	default:
		env.log("cn115_party_mode_ignored", map[string]any{"mode": mode})
		return nil
	}
}

func cn115PartyFailure() []byte {
	body := make([]byte, 4)
	binary.LittleEndian.PutUint16(body[1:], cn115PartyFailureCode)
	return body
}
