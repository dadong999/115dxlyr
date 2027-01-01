package gamewire

import "encoding/binary"

// CharacterPassMission567 describes only the mission state that is provable
// from the current PVF definition and committed gameplay progress.
type CharacterPassMission567 struct {
	ID, Progress, Goal uint32
}

// CharacterPassBoundInitial567 is the initial designated free profile.
func CharacterPassBoundInitial567(event uint32, slot uint16, daily [4]uint32, weekly [5]uint32) (uint16, []byte) {
	var d [4]CharacterPassMission567
	var w [5]CharacterPassMission567
	for i, id := range daily {
		d[i] = CharacterPassMission567{ID: id, Goal: 1}
	}
	for i, id := range weekly {
		w[i] = CharacterPassMission567{ID: id, Goal: 1}
	}
	return CharacterPassBound567(event, slot, 1, 0, false, d, w, [2]uint64{})
}

// CharacterPassBound567 projects the verified 56.7.15 progress fields.
// The native XP gauge subtracts the current PVF level threshold from the
// absolute u32 experience at body offset 3. The state byte is 1 free / 2
// premium. Each daily/weekly random mission record has ID, progress and
// state (2 already completed/credited; 0 still in progress), then a field
// not yet mapped. Claim arrays use the original one-based level index.
// Weekly fixed-mission progress is not yet mapped; callers must not treat
// that unspecified native field as new state or overwrite its database value.
func CharacterPassBound567(event uint32, slot uint16, level uint16, exp uint32, premium bool, daily [4]CharacterPassMission567, weekly [5]CharacterPassMission567, claimed [2]uint64) (uint16, []byte) {
	op, b := CharacterPassUnbound567(event)
	if b == nil || slot >= 76 || level < 1 || level > 40 || level != uint16(exp/500+1) || exp > 19500 || claimed[0]>>level != 0 || claimed[1]>>level != 0 || (!premium && claimed[1] != 0) {
		return 0, nil
	}
	b[0] = 1
	if premium {
		b[0] = 2
	}
	binary.LittleEndian.PutUint16(b[1:], level)
	binary.LittleEndian.PutUint32(b[3:], exp)
	binary.LittleEndian.PutUint32(b[23:], uint32(slot))
	for j, ms := range [][]CharacterPassMission567{daily[:], weekly[:]} {
		seen := map[uint32]bool{}
		base := 29 + 64*j
		for i, m := range ms {
			if m.ID == 0 || m.ID > 255 || seen[m.ID] || m.Goal == 0 || m.Progress > m.Goal {
				return 0, nil
			}
			seen[m.ID] = true
			o := base + 16*i
			binary.LittleEndian.PutUint32(b[o:], m.ID)
			binary.LittleEndian.PutUint32(b[o+4:], m.Progress)
			if m.Progress == m.Goal {
				binary.LittleEndian.PutUint32(b[o+8:], 2)
			}
		}
	}
	for track, mask := range claimed {
		for lv := 1; lv <= int(level); lv++ {
			if mask&(uint64(1)<<(lv-1)) != 0 {
				b[1773+100*track+lv] = 1
			}
		}
	}
	return op, b
}
