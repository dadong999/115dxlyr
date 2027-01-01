package gamewire

import (
	"encoding/binary"
	"fmt"
	"golang.org/x/text/encoding/simplifiedchinese"
)

type AwakenRequest567 struct {
	Reset  bool
	Group  uint32
	Space  byte
	Slot   uint16
	Result uint32
}

func DecodeAwaken567(raw []byte) (AwakenRequest567, error) {
	var r AwakenRequest567
	if len(raw) != 16 || raw[1] > 1 {
		return r, fmt.Errorf("unsupported awakening action or extent")
	}
	r.Reset = raw[1] == 1
	r.Group = binary.LittleEndian.Uint32(raw[2:])
	r.Space = raw[6]
	r.Slot = binary.LittleEndian.Uint16(raw[7:])
	r.Result = binary.LittleEndian.Uint32(raw[9:])
	// C2259 reset identifies only the owned slot. Both preview fields
	// must carry the reset sentinel, never a client-selected refund.
	if r.Reset && (r.Group != 0xffffffff || r.Result != 0xffffffff) {
		return r, fmt.Errorf("invalid awakening reset preview")
	}
	if (r.Space != 0 && r.Space != 3) || r.Slot > 32767 || r.Space == 0 && r.Slot < 9 || r.Result == 0 {
		return r, fmt.Errorf("invalid awaken address")
	}
	return r, nil
}

// N488 native status notice uses the same zero-mode GBK length envelope
// as RenameCooldownNotice567 and the historical equipment failure notice.
func AwakeningFailureNotice567(text string) ([]byte, error) {
	raw, e := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(text))
	if e != nil {
		return nil, e
	}
	if len(raw) == 0 || len(raw) > 256 {
		return nil, fmt.Errorf("invalid awakening notice length")
	}
	b := binary.LittleEndian.AppendUint32([]byte{0}, uint32(len(raw)))
	return append(b, raw...), nil
}
