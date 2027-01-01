package gamewire

import "encoding/binary"

// UserStateSceneCN 对照 C# UserStateCn115.Scene(actor):16 字节
// [1, actorLo, actorHi, 1, 0...]。C# Cn115Inventory.BuildRefresh 在副本内
// (QuestAdventure/QuestDungeonMenu/未回城)刷新装备外观时把它作为第 3 帧 op3
// 下发,让客户端按"场景内"状态重新应用角色模型;漏掉它时副本里角色光着。
func UserStateSceneCN(actor uint16) []byte {
	b := make([]byte, 16)
	b[0] = 1
	binary.LittleEndian.PutUint16(b[1:3], actor)
	b[3] = 1
	return b
}

// UserStateDungeonCN 对照 C# options.SceneUserStateHex("010000015741c09b3500000000000000")
// 并把角色号写入 [1:3]:进副本 / 副本菜单时 SendDungeonUserStateAsync 下发的 op3 包体。
func UserStateDungeonCN(actor uint16) []byte {
	b := []byte{1, 0, 0, 1, 0x57, 0x41, 0xc0, 0x9b, 0x35, 0, 0, 0, 0, 0, 0, 0}
	binary.LittleEndian.PutUint16(b[1:3], actor)
	return b
}
