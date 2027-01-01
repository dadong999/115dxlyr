package gamewire

import (
	"encoding/binary"
	"fmt"
)

// EquipmentDetailSection encodes the complete GetPacket_EquipmentInfo snapshot
// from the same records used by NOTI14. CN 145716cd0..145716e95 clears omitted
// slots. Empty-option rows are 134 bytes for gear (including artifacts),
// 139 for creatures and 142 for avatars.
//
// The current Store emits template/data/durability, growth state (+0e..+15)
// and magic-seal options. Inventory-only restrictions stay in the full
// NOTI13/14 rows. Reject any other unmodelled state.
// Magic-seal conversion is proven by the paired native readers: raw-record
// 1455f4060 reads +48/+4b/+4e; compact 1455f41c0 reads the same three bytes
// per option and both feed 145f885e0 and 1455eef70.
func EquipmentDetailSection(rows []SpaceRow) ([]byte, error) {
	if len(rows) > 50 {
		return nil, fmt.Errorf("too many body equipment rows")
	}
	b := []byte{byte(len(rows))}
	seen := make(map[uint16]bool, len(rows))
	for _, row := range rows {
		r := row.Record
		slot := binary.LittleEndian.Uint16(r[:2])
		template := binary.LittleEndian.Uint32(r[2:6])
		if slot >= 50 || template == 0 || template == ^uint32(0) || seen[slot] {
			return nil, fmt.Errorf("unsupported or duplicate equipment detail slot %d template %d", slot, template)
		}
		creature := isCreatureSlot(slot)
		if creature != (row.CreatureLevel > 0) || creature && (row.TableTypeAtMostEleven || binary.LittleEndian.Uint32(r[6:10]) == 0) {
			return nil, fmt.Errorf("invalid creature detail at slot %d", slot)
		}
		seen[slot] = true
		if row.SuppressBlocks || !row.TableTypeAtMostEleven && (len(row.BlockA) != 0 || len(row.BlockB) != 0 || row.Extension != 0 || row.AvatarLook != 0) {
			return nil, fmt.Errorf("unsupported equipment detail extensions for slot %d", slot)
		}
		for i, value := range r {
			if i < 13 || i >= 0x0e && i <= 0x15 || i >= 56 && i < 60 || i >= 0x45 && i <= 0x52 || i == 0x57 || i == 0x5d {
				continue
			}
			// Gift/armory equipment can bind disassembly rewards (+7b bit 7)
			// and disable resale (+bb bit 1). These are not combat fields.
			// Do not clear them from the stored state or the inventory row.
			// +c5 (197) is the equipment awakening/tuning level kept in the
			// stored 212-byte state; the actor-detail row carries the current
			// template but has no separate field for the tuning level, so it is
			// intentionally not projected here (tooltips read the full NOTI14 row).
			if !creature && !row.TableTypeAtMostEleven &&
				(i == 123 && value == 0x80 || i == 187 && value == 0x02 || i == 197) {
				continue
			}
			if value != 0 {
				return nil, fmt.Errorf("equipment detail slot %d has unmodelled record field +%x", slot, i)
			}
		}
		// 14571550a..145715679. The native reconstruction at 145715d39
		// writes template/data/flag/durability back to raw +2/+6/+a/+b.
		head := make([]byte, 40)
		head[0] = byte(slot)
		copy(head[1:12], r[2:13])
		binary.LittleEndian.PutUint32(head[24:28], row.AvatarLook)
		binary.LittleEndian.PutUint32(head[28:32], row.Extension)
		if err := ProjectWornPrefix(r, head); err != nil {
			return nil, fmt.Errorf("equipment detail slot %d growth prefix: %w", slot, err)
		}
		b = append(b, head...)
		if row.TableTypeAtMostEleven {
			b = appendLengthPrefixedBlock(b, row.BlockA)
			b = appendLengthPrefixedBlock(b, row.BlockB)
		} else if creature {
			b = append(b, 0, 0, 0, 0, 0)
		}
		// Two empty list counts surround the four-byte item period.
		// Cn115Inventory projects State[56:60] into TownEquipment.Extra.
		// Use the same renewed value that is sent in the full inventory.
		b = append(b, 0)
		b = append(b, r[56:60]...)
		b = append(b, 0)
		// 145842d35 u16 mirrors raw +45 via 145842d00.
		b = append(b, r[0x45], r[0x46])
		var options []byte
		for i := 0; i < 3; i++ {
			if r[0x48+i] != 0 {
				options = append(options, r[0x48+i], r[0x4b+i], r[0x4e+i])
			}
		}
		if r[0x47] != byte(len(options)/3) || len(options) > 0 && r[0x52] != 0xff || len(options) == 0 && (r[0x51] != 0 || r[0x52] != 0) {
			return nil, fmt.Errorf("unsupported magic-seal selection for body slot %d", slot)
		}
		// 1455f4205/4229/4237/4245; count>0 also reads selector and
		// current index at 42b8/42da. 0xff means no extra selected row.
		b = append(b, byte(len(options)/3))
		b = append(b, options...)
		if len(options) > 0 {
			b = append(b, r[0x51], r[0x52])
		}
		// Remaining scalar/blob tail is 85 bytes. The native reconstruction at
		// 145715a98 -> 145715d9c reads the byte immediately after the magic-seal
		// block into raw +57; in the 56.5 row layout that byte is tail[0].
		// 145715b01 writes its seventh byte via 1455f4730, matching raw +5d.
		// raw +57 is state[87], the forging level used by
		// ReadItemStateMetadata.Forge.
		tail := make([]byte, 85)
		tail[0] = r[0x57]
		tail[6] = r[0x5d]
		b = append(b, tail...)
	}
	return append(b, make([]byte, 14)...), nil
}
