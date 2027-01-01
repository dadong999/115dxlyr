package gamewire

import (
	"encoding/binary"
	"fmt"
)

// 56.7.15 增益强化(Buff Swap)协议。字段布局对照 C# BuffSwapCn115:
//
//	C2S 1421: u16 skill + u8 target + u8 space + u16 slot (+2 字节填充,总长 6/8)
//	S2C 1421: 成功 1 字节 + 7 个 0;失败 0 + u16 错误码(默认 19)+ 5 个 0
//	S2C 1361: 快照,u16 技能 + u8 条数 + 每条 5 字节(1,target,space,u16 slot),
//	          整包按 16 字节对齐
const (
	BuffSwapEditOpcode     = 1421
	BuffSwapSnapshotOpcode = 1361
	BuffSwapSkillTarget    = 50
	BuffSwapEmptySpace     = 50
	BuffSwapErrorCode      = 19
)

type BuffSwapRequest struct {
	Skill  uint16
	Target byte
	Space  byte
	Slot   uint16
}

// Empty 与 C# BuffSwapCn115.Request.Empty 一致:space=50 时 slot=0xffff 表示
// 清空该目标(技能选择目标是 slot 固定 0xffff,装备目标是清空绑定)。
func (r BuffSwapRequest) Empty() bool {
	return r.Space == BuffSwapEmptySpace && r.Slot == 0xffff
}

type BuffSwapEntry struct {
	Target byte
	Space  byte
	Slot   uint16
}

func ParseBuffSwapRequest(body []byte) (BuffSwapRequest, error) {
	var r BuffSwapRequest
	if len(body) != 6 && len(body) != 8 {
		return r, fmt.Errorf("invalid CN buff registration length %d", len(body))
	}
	r.Skill = binary.LittleEndian.Uint16(body[0:2])
	r.Target = body[2]
	r.Space = body[3]
	r.Slot = binary.LittleEndian.Uint16(body[4:6])
	return r, nil
}

// BuffSwapResult 生成 CMD1421 的 8 字节回执。errCode=256 在 C# 需要结构化错误,
// 这里的调用方只用默认 19,遇到 256 退回 19。
func BuffSwapResult(success bool, errCode uint16) []byte {
	if errCode == 256 {
		errCode = BuffSwapErrorCode
	}
	out := make([]byte, 8)
	if success {
		out[0] = 1
		return out
	}
	binary.LittleEndian.PutUint16(out[1:3], errCode)
	return out
}

// BuffSwapSnapshot 生成 CMD1361 快照(16 字节对齐)。
func BuffSwapSnapshot(skill uint16, entries []BuffSwapEntry) ([]byte, error) {
	if len(entries) > 50 {
		return nil, fmt.Errorf("invalid CN buff snapshot: too many entries")
	}
	seen := map[byte]bool{}
	for _, e := range entries {
		if e.Target >= 50 || e.Space == 50 || e.Slot == 0xffff || seen[e.Target] {
			return nil, fmt.Errorf("invalid CN buff snapshot")
		}
		seen[e.Target] = true
	}
	size := (3 + 5*len(entries) + 15) / 16 * 16
	out := make([]byte, size)
	binary.LittleEndian.PutUint16(out[0:2], skill)
	out[2] = byte(len(entries))
	for i, e := range entries {
		off := 3 + i*5
		out[off] = 1
		out[off+1] = e.Target
		out[off+2] = e.Space
		binary.LittleEndian.PutUint16(out[off+3:], e.Slot)
	}
	return out, nil
}
