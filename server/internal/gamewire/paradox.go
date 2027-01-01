package gamewire

import "encoding/binary"

// ParadoxHuntInfo 组装 N2842 讨伐配额(16 字节,u32 在偏移 0)。
func ParadoxHuntInfo(quota uint32) []byte {
	b := make([]byte, 16)
	binary.LittleEndian.PutUint32(b[0:4], quota)
	return b
}

// ParadoxHuntReward 组装 N2843 讨伐奖励(1080 字节 = 90 条 12 字节)。
// 空槽位首字节写 4;有奖励时第 0 条写 [0, 0,0,0, u32 item, u16 count, ...]。
func ParadoxHuntReward(itemID uint32, count uint16) []byte {
	b := make([]byte, 1080)
	for i := 0; i < 90; i++ {
		b[i*12] = 4
	}
	if itemID != 0 && count > 0 {
		b[0] = 0
		binary.LittleEndian.PutUint32(b[4:8], itemID)
		binary.LittleEndian.PutUint16(b[8:10], count)
	}
	return b
}

func ParadoxRelicSlot(body []byte) byte {
	if len(body) >= 2 {
		return body[1]
	}
	if len(body) == 1 {
		return body[0]
	}
	return 0
}
