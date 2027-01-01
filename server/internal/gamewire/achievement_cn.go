package gamewire

import (
	"encoding/binary"
	"math"
)

// AchievementCategoryRowCN / AchievementEntryRowCN 是 N2168 快照的行格式入参。
// 与 characters.AchievementCategoryCN / AchievementEntryCN 字段一致,避免 gamewire
// 反向依赖 characters 包(调用方按行拷贝)。
type AchievementCategoryRowCN struct {
	ID int32
	X  int32
	Y  int32
}

type AchievementEntryRowCN struct {
	ID       int32
	Stage    int32
	Progress int32
	D        int32
	E        int32
}

// 对应 C# Cn115Achievements: CategoryRowBytes=12, AchievementRowBytes=20, NoticeTailBytes=10。
const (
	achievementCategoryRowBytes = 12
	achievementEntryRowBytes    = 20
	achievementNoticeTailBytes  = 10
)

// AchievementNoticeCN 按 C# Cn115Achievements.BuildNotice 组装 N2168 成就快照体:
//
//	i32 分类数 + 分类×{i32 id, i32 x, i32 y}
//	+ i32 成就数 + 成就×{i32 id, i32 stage, i32 progress, i32 d, i32 e}
//	+ i32 总积分 + u16 铭牌 + f32 完成百分比。
func AchievementNoticeCN(categories []AchievementCategoryRowCN, entries []AchievementEntryRowCN, total int32, reputation uint16, percent float32) []byte {
	size := 4 + len(categories)*achievementCategoryRowBytes + 4 + len(entries)*achievementEntryRowBytes + achievementNoticeTailBytes
	buf := make([]byte, size)
	c := 0
	binary.LittleEndian.PutUint32(buf[c:], uint32(len(categories)))
	c += 4
	for _, row := range categories {
		binary.LittleEndian.PutUint32(buf[c:], uint32(row.ID))
		binary.LittleEndian.PutUint32(buf[c+4:], uint32(row.X))
		binary.LittleEndian.PutUint32(buf[c+8:], uint32(row.Y))
		c += achievementCategoryRowBytes
	}
	binary.LittleEndian.PutUint32(buf[c:], uint32(len(entries)))
	c += 4
	for _, row := range entries {
		binary.LittleEndian.PutUint32(buf[c:], uint32(row.ID))
		binary.LittleEndian.PutUint32(buf[c+4:], uint32(row.Stage))
		binary.LittleEndian.PutUint32(buf[c+8:], uint32(row.Progress))
		binary.LittleEndian.PutUint32(buf[c+12:], uint32(row.D))
		binary.LittleEndian.PutUint32(buf[c+16:], uint32(row.E))
		c += achievementEntryRowBytes
	}
	binary.LittleEndian.PutUint32(buf[c:], uint32(total))
	c += 4
	binary.LittleEndian.PutUint16(buf[c:], reputation)
	c += 2
	binary.LittleEndian.PutUint32(buf[c:], math.Float32bits(percent))
	return buf
}
