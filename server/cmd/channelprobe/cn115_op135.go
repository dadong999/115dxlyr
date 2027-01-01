package main

import "encoding/binary"

func init() { registerCn115Proto(135, cn115Op135CharacterRename) }

// cn115CharacterRenameResult 是 Cn110CharacterRename.Result:
// 成功 [1],失败 [0, errLo, errHi]。Go 未接改名卡/改名服务,统一回 Result(2)。
func cn115CharacterRenameResult(errCode uint16) []byte {
	if errCode == 0 {
		return []byte{1}
	}
	return []byte{0, byte(errCode), byte(errCode >> 8)}
}

// cn115Op135CharacterRename mirrors Cn110CharacterRenameHandler (C135 角色改名):
//
//	body: u8 rosterIndex(@0), u32 oldLen(@1, 1..64), oldName(5..),
//	u32 newLen(@next, 1..12), newName(next+4..), u8 branch, u16 slot。
//	body 长度 16..96 且为 16 的倍数,新名字不得含 NUL。
//	任何失败都回 cat1 C135 的 Result(2)。
func cn115Op135CharacterRename(env compatOpEnv) error {
	if len(env.raw) < 29 {
		return nil
	}
	body := env.plain
	if cn115ParseCharacterRename(body) == nil {
		env.log("cn115_character_rename_rejected", map[string]any{"reason": "bad_request"})
		return env.send(1, 135, cn115CharacterRenameResult(2))
	}
	env.log("cn115_character_rename_unavailable", map[string]any{"len": len(body)})
	return env.send(1, 135, cn115CharacterRenameResult(2))
}

// cn115CharacterRenameReq 是 C135 解析结果(字段与 Cn110CharacterRename.Parse 一致)。
type cn115CharacterRenameReq struct {
	RosterIndex byte
	OldName     []byte
	NewName     []byte
	Branch      byte
	Slot        uint16
}

func cn115ParseCharacterRename(body []byte) *cn115CharacterRenameReq {
	if len(body) < 16 || len(body) > 96 || len(body)%16 != 0 {
		return nil
	}
	oldLen := binary.LittleEndian.Uint32(body[1:5])
	if oldLen < 1 || oldLen > 64 || uint64(9)+uint64(oldLen) > uint64(len(body)) {
		return nil
	}
	next := 5 + int(oldLen)
	newLen := binary.LittleEndian.Uint32(body[next : next+4])
	if newLen < 1 || newLen > 12 || uint64(next)+7+uint64(newLen) > uint64(len(body)) {
		return nil
	}
	name := body[next+4 : next+4+int(newLen)]
	for _, b := range name {
		if b == 0 {
			return nil
		}
	}
	tail := next + 4 + int(newLen)
	return &cn115CharacterRenameReq{
		RosterIndex: body[0],
		OldName:     body[5 : 5+int(oldLen)],
		NewName:     name,
		Branch:      body[tail],
		Slot:        binary.LittleEndian.Uint16(body[tail+1 : tail+3]),
	}
}
