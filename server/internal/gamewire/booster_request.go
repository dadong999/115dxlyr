package gamewire

import (
	"encoding/binary"
	"fmt"
)

// Native1406154c0: slot16, count32, two selector bytes. A batch count is
// not a one-byte boolean; never truncate it or assume it must equal1.
func DecodeWeightedBooster(p []byte) (uint16, uint32, error) {
	if len(p) != 8 {
		return 0, 0, fmt.Errorf("not a plain weighted-box request")
	}
	slot := binary.LittleEndian.Uint16(p)
	count := binary.LittleEndian.Uint32(p[2:])
	if count == 0 || count > 100 || p[6] != 0 || p[7] != 0 {
		return 0, 0, fmt.Errorf("invalid batch count or unsupported selection (max100 per request)")
	}
	return slot, count, nil
}

// DecodeWeightedBooster567 decodes the native eight-byte current request. The
// per-item source determines its actual batch policy after inventory lookup;
// the transport envelope only rejects malformed/unreasonably large requests.
func DecodeWeightedBooster567(p []byte) (uint16, uint32, error) {
	if len(p) != 8 {
		return 0, 0, fmt.Errorf("not a plain weighted-box request")
	}
	slot := binary.LittleEndian.Uint16(p)
	count := binary.LittleEndian.Uint32(p[2:])
	if count == 0 || count > 10000 || p[6] != 0 || p[7] != 0 {
		return 0, 0, fmt.Errorf("invalid native booster quantity or flags")
	}
	return slot, count, nil
}
