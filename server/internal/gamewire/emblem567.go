package gamewire

import (
	"encoding/binary"
	"fmt"
	"math"

	"dnflocal/internal/characters"
)

// ActorEmblemOffset567 works on the common mode-0 profile before ActorBasic567
// inserts its extra four bytes. The last 124 *consumed* bytes of the entity
// tail hold the stars. The Go profile has additional padding after that tail.
func ActorEmblemOffset567(body []byte) (int, error) {
	if !IsEntry565ActorBasic(body) {
		return 0, fmt.Errorf("invalid 56.7 emblem source")
	}
	name := binary.LittleEndian.Uint32(body[185:])
	if name == 0 || name >= 32 {
		return 0, fmt.Errorf("invalid emblem owner name length")
	}
	countPos := 195 + int(name)
	count := int(body[countPos])
	if count > actorBasic565MaxEquipmentRows {
		return 0, fmt.Errorf("too many emblem owner appearance rows")
	}
	pos := countPos + 1
	for range count {
		if len(body)-pos < actorBasic565EquipmentRowSize {
			return 0, fmt.Errorf("truncated appearance row")
		}
		extra := binary.LittleEndian.Uint32(body[pos+5:])
		if extra > uint32(len(body)-pos-actorBasic565EquipmentRowSize) {
			return 0, fmt.Errorf("truncated appearance extension")
		}
		pos += actorBasic565EquipmentRowSize + int(extra)
	}
	const suffixSize = 261
	if len(body)-pos < suffixSize {
		return 0, fmt.Errorf("truncated emblem owner tail")
	}
	suffix := body[pos:]
	pet := binary.LittleEndian.Uint32(suffix[35:])
	if pet >= 31 {
		return 0, fmt.Errorf("invalid pet name length")
	}
	guild := binary.LittleEndian.Uint32(suffix[46+pet:])
	if guild >= 64 || len(suffix) < suffixSize+int(pet+guild) {
		return 0, fmt.Errorf("invalid guild or star tail length")
	}
	return pos + suffixSize + int(pet+guild) - 124, nil
}

// CN's group headers are [index, resonance, level, reserved]. The empty
// inventory sentinel is ffffffff, not zero (which displays the gold icon).
func WithActorEmblems567(body []byte, board characters.EmblemBoard567) ([]byte, error) {
	at, err := ActorEmblemOffset567(body)
	if err != nil {
		return nil, err
	}
	out := append([]byte(nil), body...)
	suffix := out[at : at+124]
	for i := range 5 {
		head := suffix[20*i : 20*i+4]
		if binary.LittleEndian.Uint32(head) == 0 {
			head[0], head[2] = byte(i), 1
		}
		if head[0] != byte(i) {
			return nil, fmt.Errorf("invalid star group %d", i)
		}
	}
	for group, slots := range board {
		for slot, id := range slots {
			if slot >= characters.EmblemSlots567(group) {
				if id != 0 {
					return nil, fmt.Errorf("invalid star slot")
				}
				continue
			}
			off := group*20 + 4 + slot*4
			if group >= 5 {
				off = 108 + (group-5)*8 + slot*4
			}
			if id == 0 {
				id = math.MaxUint32
			}
			binary.LittleEndian.PutUint32(suffix[off:], id)
		}
	}
	return out, nil
}

func DecodeEmblem567(p []byte) (characters.EmblemChange567, error) {
	var r characters.EmblemChange567
	if len(p) != 32 || p[0] != 0 {
		return r, fmt.Errorf("invalid emblem request length or mode")
	}
	for _, b := range p[21:] {
		if b != 0 {
			return r, fmt.Errorf("unknown emblem extension")
		}
	}
	r.Group = int(binary.LittleEndian.Uint32(p[1:]))
	r.BagSlot = int(int32(binary.LittleEndian.Uint32(p[5:])))
	r.Template = binary.LittleEndian.Uint32(p[9:])
	r.Slot = int(binary.LittleEndian.Uint32(p[13:]))
	r.Previous = binary.LittleEndian.Uint32(p[17:])
	// Existing zero-filled profiles sent previous=0. Only accept it as an
	// empty slot on insert. A zero removal must never refund a phantom item.
	if r.Previous == math.MaxUint32 {
		r.Previous = 0
	}
	if r.BagSlot == -1 && r.Template == math.MaxUint32 {
		r.Template = 0
	} else if r.Template == 0 || r.Template == math.MaxUint32 {
		return r, fmt.Errorf("invalid emblem source identity")
	}
	return r, r.Validate()
}

// StarEmblemCn115: result header, operation (remove=1, set=2), slot,
// template and five zero trailer bytes, padded to 24.
func EmblemReply567(r characters.EmblemChange567, success bool) []byte {
	b := make([]byte, 24)
	if !success {
		binary.LittleEndian.PutUint16(b[1:], 19)
		return b
	}
	b[0] = 1
	b[5] = 2
	binary.LittleEndian.PutUint32(b[9:], uint32(r.Slot))
	binary.LittleEndian.PutUint32(b[13:], r.Template)
	if r.Template == 0 {
		b[5] = 1
		binary.LittleEndian.PutUint32(b[13:], math.MaxUint32)
	}
	return b
}

// WithActorEmblemsAndSymbols567 projects both the star emblem board and the
// 15-byte symbol emblem resonance state into the final 16 bytes of the same
// 124-byte entity tail (bytes 108..123).
func WithActorEmblemsAndSymbols567(body []byte, board characters.EmblemBoard567, symbols []byte) ([]byte, error) {
	out, err := WithActorEmblems567(body, board)
	if err != nil {
		return nil, err
	}
	if len(symbols) != 15 {
		return out, nil
	}
	at, err := ActorEmblemOffset567(out)
	if err != nil {
		return nil, err
	}
	copy(out[at+108:at+123], symbols[:15])
	out[at+123] = 0
	return out, nil
}
