package gamewire

import "encoding/binary"

// 心情登录解锁 / 称号成就登录同步的协议体。
// 对照 C# 参考实现:Cn110AccountItemRules.Owned / Cn115TitleAchievementWire.BuildSyncBody。

// MoodOwnedPageBody 组装 CN1545 第 5 页(账号已解锁心情列表):
//
//	u8 page(=5) + u16 角色列表长度(固定 0) + u16 账号列表长度 +
//	count×8B(u32 心情 + 4B 0) + 5B trailer(全 0) + 补齐到 8 字节倍数
func MoodOwnedPageBody(moods []uint16) []byte {
	if len(moods) > 65535 {
		moods = moods[:65535]
	}
	body := make([]byte, (5+8*len(moods)+5+7)&^7)
	body[0] = 5
	// 第 5 页角色列表必须为空,列表主体是账号级解锁心情。
	binary.LittleEndian.PutUint16(body[1:3], 0)
	binary.LittleEndian.PutUint16(body[3:5], uint16(len(moods)))
	for i, mood := range moods {
		binary.LittleEndian.PutUint32(body[5+i*8:9+i*8], uint32(mood))
	}
	return body
}

// TitleAchievementSyncEntry 是 N345 登录同步的一条称号成就记录。
type TitleAchievementSyncEntry struct {
	QuestID   uint32
	Remaining uint32
}

// TitleAchievementSyncBody 组装 N345 称号成就登录同步:
//
//	u32 count + count×(u32 questId, u16 rem0, u16 rem1, u16 rem2) + 16B 尾部
//
// C# BuildSyncBody 以 10 字节步长写 questId 与 remaining(u32),剩余 2 字节为 0;
// 尾部 16 字节全 0,整体按 8 字节对齐。
func TitleAchievementSyncBody(entries []TitleAchievementSyncEntry) []byte {
	unpadded := 4 + len(entries)*10 + 16
	body := make([]byte, (unpadded+7)&^7)
	binary.LittleEndian.PutUint32(body[0:4], uint32(len(entries)))
	cursor := 4
	for _, e := range entries {
		binary.LittleEndian.PutUint32(body[cursor:cursor+4], e.QuestID)
		binary.LittleEndian.PutUint32(body[cursor+4:cursor+8], e.Remaining)
		cursor += 10
	}
	return body
}
