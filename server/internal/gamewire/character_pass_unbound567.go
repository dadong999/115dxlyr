package gamewire

import "encoding/binary"

// CharacterPassUnbound567 is the neutral account event profile actually read
// by CN 56.7.15. N2096 (802) and N2393 (2698) both read exactly 0x7ba raw
// bytes, initialize the u16 at offset 1 to 1 and the signed bound-character
// index at offset 23 to -1. A zero index falsely marks the first roster row.
// All other fields in the native neutral reader structure are zero; event
// calendar/configuration are separate from this saved progress profile.
// This encoder must not be used for a persisted binding or progress record.
func CharacterPassUnbound567(event uint32) (uint16, []byte) {
	var op uint16
	switch event {
	case 802:
		op = 2096
	case 2698:
		op = 2393
	default:
		return 0, nil
	}
	b := make([]byte, 0x7ba)
	binary.LittleEndian.PutUint16(b[1:], 1)
	binary.LittleEndian.PutUint32(b[23:], ^uint32(0))
	return op, b
}
