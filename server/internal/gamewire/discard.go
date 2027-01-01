package gamewire

import "encoding/binary"

// DiscardAck 是 CMD18(ENUM_CMDPACKET_DELETE_ITEM,"丢弃")的成功应答体。
//
// 取证:处理器 `0x1456C1310` 在类 1 成功字节之后**先读一个 u32**(全函数唯一一次包读取,
// `packet_reads.py function-1456c1310-full.asm`),把它当**长度**用——`0x147244C90` 取游标、
// `0x148A7DB20` 按该长度把正文拷到栈上、`0x147243B90` 消费掉同样多的字节——最后
// `0x148A5F010` → `0x148A5E0B0(对象, 正文, 1)` 把正文当 protobuf 解析进一个对象,解析成功
// (`al == 1`)才走正常分支;正常分支会按正文里的条目循环取物品对象并刷新管理器。
//
// 所以正文不能空:2026-09-16 实测发 5 字节(成功字节 + 长度 0)时,客户端在收到应答约 2 秒后
// **闪退**(client/CrashDNF2.cra),与"条目向量为空但循环上界不是 0"相符。
//
// 这里把客户端自己发来的那段正文**原样回显**:请求与应答是同一套生成代码的消息形状
// (字段 2 = 空间/列表类型、字段 3 = 条目 {1:1, 2:格号, 3:模板号, 4:数量}、字段 4 = 0),
// 回显保证解析一定成功且字段齐全。**待实测**:若客户端仍拒绝,下一步改为如实回失败
// (`characters.Refusal()`,不会闪退但丢弃不生效),再找官方式应答样本定案。
func DiscardAck(body []byte) []byte {
	b := make([]byte, 0, 5+len(body))
	b = append(b, 1)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(body)))
	return append(b, body...)
}

// SkillMaterialReply confirms a reason-2 C18 with the charged slot and
// count. The client expects a length-prefixed reply, not the request body.
func SkillMaterialReply(space byte, slot uint16, count uint32, success bool) []byte {
	return SkillMaterialReplyReason(space, slot, count, 2, success)
}

// SkillMaterialReplyReason echoes the consumed entry's reason (2 normal skill
// material, 3/5 crystal contract material) like C# SkillMaterialCn115.Reply.
func SkillMaterialReplyReason(space byte, slot uint16, count uint32, reason byte, success bool) []byte {
	body := binary.AppendUvarint([]byte{8}, uint64(space))
	out := []byte{0, 19, 0}
	if success {
		row := binary.AppendUvarint([]byte{8}, uint64(slot))
		row = binary.AppendUvarint(append(row, 16), uint64(count))
		row = append(row, 24, reason)
		body = append(body, 18, byte(len(row)))
		body = append(body, row...)
		body = binary.AppendUvarint(append(body, 24), ^uint64(0))
		out = []byte{1}
	} else {
		body = append(body, 24, 19)
	}
	out = binary.LittleEndian.AppendUint32(out, uint32(len(body)))
	out = append(out, body...)
	return append(out, make([]byte, (-len(out))&15)...)
}

// DeletedItems 是 NOTI18"这些格子的物品没了"的通知。
//
// 取证:处理器 `0x145728390` 先读 `u16 条数`,循环里每次读 `u16 格号`(拿去
// `0x145F62050` 取格子对象、再按该格物品算管理器)与 `u16 列表类型`。
// 与 CMD18 的成功应答配对使用:应答让客户端知道操作成功,通知把格子从客户端列表里摘掉。
func DeletedItems(listType uint16, slots []uint16) []byte {
	b := binary.LittleEndian.AppendUint16(nil, uint16(len(slots)))
	for _, slot := range slots {
		b = binary.LittleEndian.AppendUint16(b, slot)
		b = binary.LittleEndian.AppendUint16(b, listType)
	}
	return b
}
