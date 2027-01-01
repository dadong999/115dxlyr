package gamewire

import (
	"encoding/binary"
	"fmt"
)

// 56.7.15 装备调适/升品协议，对照 C# EquipmentAwakeningCn115:
//
//	C2S 2259 (16B): u8 opaque, u8 action, i32 materialGroup, u8 space,
//	                i16 slot, u32 resultItem
//	S2C 2259 (8B):  成功 01 + 7×00；失败 8×00
//	设备状态 212B:  [2..5] 当前模板，[197] 当前调适等级(0..3)，[123] 0x10/0x20 标记
type AwakeningRequest struct {
	Opaque    byte
	Action    byte
	Group     int32
	Space     byte
	Slot      int16
	ResultItem uint32
}

func ParseAwakeningRequest(body []byte) (AwakeningRequest, error) {
	var r AwakeningRequest
	if len(body) != 16 {
		return r, fmt.Errorf("invalid equipment awakening request length %d", len(body))
	}
	r.Opaque = body[0]
	r.Action = body[1]
	r.Group = int32(binary.LittleEndian.Uint32(body[2:6]))
	r.Space = body[6]
	r.Slot = int16(binary.LittleEndian.Uint16(body[7:9]))
	r.ResultItem = binary.LittleEndian.Uint32(body[9:13])
	return r, nil
}

func AwakeningLevel(state []byte) (byte, error) {
	if len(state) != 212 {
		return 0, fmt.Errorf("invalid equipment awakening state length %d", len(state))
	}
	return state[197], nil
}

// ApplyAwakening mirrors EquipmentAwakeningCn115.Apply: writes the new
// template and level, and clears journal-only/upgrade bits on promotion.
func ApplyAwakening(state []byte, level byte, resultItem uint32, upgrade bool) ([]byte, error) {
	if len(state) != 212 {
		return nil, fmt.Errorf("invalid equipment awakening state length %d", len(state))
	}
	out := append([]byte(nil), state...)
	binary.LittleEndian.PutUint32(out[2:6], resultItem)
	out[197] = level
	if upgrade {
		out[123] &= 0xCF
	}
	return out, nil
}

func AwakeningSuccess() []byte {
	return []byte{1, 0, 0, 0, 0, 0, 0, 0}
}

func AwakeningFailure() []byte {
	return make([]byte, 8)
}
