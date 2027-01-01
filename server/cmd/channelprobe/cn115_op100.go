package main

import "encoding/binary"

func init() { registerCn115Proto(100, cn115Op100CreatureRename) }

const cn115CreatureRenameBadName = 159

// cn115Op100CreatureRename mirrors Cn110CreatureRenameHandler (C100 宠物改名卡):
//
//	frame 29 或 45B; body: u16 slot(@0, 376..431), u8 kind(@2, 必须 7),
//	u32 nameLen(@3, 1..19), name(@7, nameLen 字节), 尾部补零到 16B 对齐。
//	失败回 [0, errLo, errHi];名字含空白或 "%'\"<>\\|" 时 err=159,其余结构/物品错误 err=0。
//
// Go 未接宠物改名卡消耗与宠物名存档,合法请求同样走 C# 的失败分支回 [0,0,0]。
func cn115Op100CreatureRename(env compatOpEnv) error {
	if env.role == nil || (len(env.raw) != 29 && len(env.raw) != 45) {
		return nil
	}
	body := env.plain
	var errCode uint16
	if len(body) >= 7 && body[2] == 7 {
		slot := binary.LittleEndian.Uint16(body[0:2])
		nameLen := binary.LittleEndian.Uint32(body[3:7])
		if slot >= 376 && slot <= 431 && nameLen >= 1 && nameLen <= 19 && 7+int(nameLen) <= len(body) {
			name := body[7 : 7+int(nameLen)]
			restZero := true
			for _, b := range body[7+int(nameLen):] {
				if b != 0 {
					restZero = false
					break
				}
			}
			if restZero && !cn115CreatureNameUsable(name) {
				errCode = cn115CreatureRenameBadName
			}
		}
	}
	env.log("cn115_creature_rename_rejected", map[string]any{"error": errCode})
	return env.send(1, 100, []byte{0, byte(errCode), byte(errCode >> 8)})
}

// cn115CreatureNameUsable 对应 C# 的名字检查:空白或 "%'\"<>\\|" 视为非法。
func cn115CreatureNameUsable(name []byte) bool {
	if len(name) == 0 {
		return false
	}
	for _, b := range name {
		if b <= 0x20 || b == 0x7f {
			return false
		}
		switch b {
		case '%', '"', '\'', '<', '>', '\\', '|':
			return false
		}
	}
	return true
}
