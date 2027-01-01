package gamewire

import "encoding/binary"

// PassEventCn115 notifications (2996 state / 2997 missions / 2998 rewards) and
// claim command 2486. Shared by the ordinary battle pass (2763) and both
// character passes (802 breaker / 2698 female blue fist).
const (
	PassStateNotification567   = 2996
	PassMissionNotification567 = 2997
	PassRewardNotification567  = 2998
	PassClaimCommand567        = 2486
)

type PassMissionRow567 struct {
	Mission   uint16
	Progress  uint32
	Completed bool
}

// PassStateBody567 mirrors PassEventCn115.BuildState (24 bytes).
func PassStateBody567(event uint32, tier byte, level uint32, exp uint32) []byte {
	b := make([]byte, 24)
	binary.LittleEndian.PutUint32(b[0:], event)
	b[4] = 1
	b[5] = tier
	binary.LittleEndian.PutUint32(b[6:], level)
	binary.LittleEndian.PutUint32(b[10:], exp)
	return b
}

// PassMissionBody567 mirrors PassEventCn115.BuildMissions (240 bytes).
func PassMissionBody567(event uint32, weekGained, cap uint32, daily, repeat []PassMissionRow567) []byte {
	b := make([]byte, 240)
	binary.LittleEndian.PutUint32(b[0:], event)
	binary.LittleEndian.PutUint32(b[4:], weekGained)
	binary.LittleEndian.PutUint32(b[8:], cap)
	for i := 0; i < len(daily) && i < 4; i++ {
		off := 12 + i*8
		binary.LittleEndian.PutUint16(b[off:], daily[i].Mission)
		binary.LittleEndian.PutUint32(b[off+2:], daily[i].Progress)
		if daily[i].Completed {
			b[off+6] = 1
			b[off+7] = 1
		}
	}
	for i := 0; i < len(repeat) && i < 8; i++ {
		off := 156 + i*10
		binary.LittleEndian.PutUint16(b[off:], repeat[i].Mission)
		binary.LittleEndian.PutUint64(b[off+2:], uint64(repeat[i].Progress))
	}
	return b
}

// PassRewardBody567 mirrors PassEventCn115.BuildRewards (32 bytes).
func PassRewardBody567(event uint32, free, paid uint64) []byte {
	b := make([]byte, 32)
	binary.LittleEndian.PutUint32(b[0:], event)
	binary.LittleEndian.PutUint64(b[4:], free)
	binary.LittleEndian.PutUint64(b[12:], paid)
	return b
}
