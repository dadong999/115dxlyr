package gamewire

import (
	"dnflocal/internal/characters"
	"encoding/binary"
	"fmt"
)

func IsQuickAutoOptions567(scope, group byte) bool {
	return characters.QuickAutoShape567(scope, group) != 0
}
func DecodeQuickAutoOptions567(body []byte) (byte, byte, map[uint16]uint16, error) {
	if len(body) < 8 {
		return 0, 0, nil, fmt.Errorf("short quick option request")
	}
	scope, group := body[1], body[2]
	cap := characters.QuickAutoShape567(scope, group)
	n := binary.LittleEndian.Uint32(body[4:])
	if cap == 0 || n > uint32(cap) || scope == 0 && n == 0 || len(body) != (8+int(n)*4+7)&^7 {
		return 0, 0, nil, fmt.Errorf("invalid quick option extent")
	}
	rows := map[uint16]uint16{}
	for i := 0; i < int(n); i++ {
		p := 8 + i*4
		k, v := binary.LittleEndian.Uint16(body[p:]), binary.LittleEndian.Uint16(body[p+2:])
		if _, dup := rows[k]; dup || k >= cap {
			return 0, 0, nil, fmt.Errorf("invalid quick option key")
		}
		rows[k] = v
	}
	for _, b := range body[8+int(n)*4:] {
		if b != 0 {
			return 0, 0, nil, fmt.Errorf("invalid quick option padding")
		}
	}
	return scope, group, rows, nil
}
func QuickAutoSnapshot567(scope, group byte, rows map[uint16]uint16, present bool) ([]byte, error) {
	cap := characters.QuickAutoShape567(scope, group)
	if cap == 0 || len(rows) > int(cap) || !present && len(rows) > 0 {
		return nil, fmt.Errorf("invalid quick option snapshot")
	}
	// Exact old Cn110QuickOptions / Cn110PreferenceWire.RestoreScoped
	// N2822: 5122 bytes, descriptor1 for character group13, descriptor3 for
	// both scopes of group26. Preserve ushort raw values + presence bytes.
	b := make([]byte, 5122)
	b[1], b[2], b[3] = scope, group, 3
	if group == 12 || group == 13 {
		b[3] = 1
	}
	if present {
		b[4] = 1
	}
	for i := 6; i < 6+int(cap)*2; i++ {
		b[i] = 255
	}
	for k, v := range rows {
		if k >= cap {
			return nil, fmt.Errorf("invalid quick option snapshot key")
		}
		binary.LittleEndian.PutUint16(b[6+int(k)*2:], v)
		b[6+int(cap)*2+int(k)] = 1
	}
	return b, nil
}
