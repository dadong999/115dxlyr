package gamewire

import (
	"encoding/binary"
	"fmt"
	"math"
)

type ArmoryChoice struct {
	BodySlot uint16
	Space    byte
	Slot     uint16
	Target   uint32
}

type ArmoryRequest struct {
	MaterialGroup     int32
	Choices           []ArmoryChoice
	Single, Alternate byte
	Window            uint32
	Count             int32
}

// C2260 has a fixed array for body slots 12..25, with cleared entries
// represented by UINT_MAX. Title and the gap before earrings are reserved.
func ParseArmoryTransform(b []byte) (ArmoryRequest, error) {
	var r ArmoryRequest
	if len(b) != 120 {
		return r, fmt.Errorf("armory request length %d", len(b))
	}
	le := binary.LittleEndian
	r.MaterialGroup = int32(le.Uint32(b[1:]))
	r.Single, r.Count, r.Alternate, r.Window = b[103], int32(le.Uint32(b[104:])), b[108], le.Uint32(b[109:])
	seen := make(map[uint32]bool)
	for i := 0; i < 14; i++ {
		f := b[5+i*7:]
		id := le.Uint32(f[3:])
		if id == math.MaxUint32 {
			continue
		}
		space, slot := f[0], le.Uint16(f[1:])
		if i == 1 || i == 12 || id == 0 || id > math.MaxInt32 || slot > math.MaxInt16 || space != 0 && space != 3 && space != 36 || space == 36 && r.Count <= 0 {
			return r, fmt.Errorf("invalid armory choice %d", i)
		}
		address := uint32(space)<<16 | uint32(slot)
		if space != 36 && seen[address] {
			return r, fmt.Errorf("duplicate armory source")
		}
		seen[address] = true
		r.Choices = append(r.Choices, ArmoryChoice{BodySlot: uint16(12 + i), Space: space, Slot: slot, Target: id})
	}
	if len(r.Choices) == 0 {
		return r, fmt.Errorf("empty armory selection")
	}
	return r, nil
}

// C2474 sends a short selector, an embedded LE part-set ID or no selector.
// A missing selector defers to the character's current equipment.
func ParseHolySet(b []byte) (uint32, error) {
	if len(b) == 0 {
		return 0, nil
	}
	var set uint32
	for i := 0; i+2 <= len(b); i++ {
		id := uint32(binary.LittleEndian.Uint16(b[i:]))
		if id >= 16201 && id <= 16212 {
			if set != 0 && set != id {
				return 0, fmt.Errorf("ambiguous holy set")
			}
			set = id
		}
	}
	if set != 0 {
		return set, nil
	}
	if b[0] <= 12 {
		return 16200 + max(1, uint32(b[0])), nil
	}
	return 0, fmt.Errorf("unknown holy set")
}

// C2474/C2475 holy unseal requests carry no selector and share one 16-byte
// result. The native failure code is 19; success reserved bytes stay zero.
func HolyUnsealResult(success bool) []byte {
	b := make([]byte, 16)
	if success {
		b[0] = 1
	} else {
		binary.LittleEndian.PutUint16(b[1:], 19)
	}
	return b
}

// The failure code moves the window metadata by two bytes. C2474 uses
// the same 16-byte result, with a zero-valued request.
func (r ArmoryRequest) Result(success bool) []byte {
	b := make([]byte, 16)
	offset := 1
	if success {
		b[0] = 1
	} else {
		binary.LittleEndian.PutUint16(b[1:], 1)
		offset = 3
	}
	b[offset+4], b[offset+5] = r.Alternate, r.Single
	binary.LittleEndian.PutUint32(b[offset+6:], r.Window)
	return b
}
