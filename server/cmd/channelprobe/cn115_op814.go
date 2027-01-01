package main

import (
	"encoding/binary"
	"fmt"
)

func init() { registerCn115Proto(814, cn115RaidApplication) }

// cn115RaidApplication mirrors Cn115RaidRecruitmentHandler for C814 (raid
// application). C# needs a raid lobby and an available applicant; when either
// is missing it throws and sends nothing, so the Go server validates the
// request shape and stays silent while raid lobbies are not served.
func cn115RaidApplication(env compatOpEnv) error {
	if len(env.raw) <= 13 || env.role == nil {
		return nil
	}
	body := env.plain
	if len(body) < 16 {
		env.log("cn115_raid_application_invalid", map[string]any{"bytes": len(body)})
		return nil
	}
	count := int(body[0])
	if count < 1 || count > 20 {
		env.log("cn115_raid_application_invalid", map[string]any{"count": count})
		return nil
	}
	if want := (12 + 5*count + 15) / 16 * 16; len(body) != want {
		env.log("cn115_raid_application_invalid", map[string]any{"bytes": len(body), "want": want})
		return nil
	}
	seen := map[string]bool{}
	for i := 0; i < count; i++ {
		at := 1 + i*5
		key := binary.LittleEndian.Uint16(body[at+1:])
		if key == 0 || key == 0xffff {
			env.log("cn115_raid_application_invalid", map[string]any{"target": key})
			return nil
		}
		id := fmt.Sprintf("%d/%d/%d", body[at+3], body[at], key)
		if seen[id] {
			env.log("cn115_raid_application_invalid", map[string]any{"duplicate": id})
			return nil
		}
		seen[id] = true
	}
	env.log("cn115_raid_application_unavailable", map[string]any{"targets": count})
	return nil
}
