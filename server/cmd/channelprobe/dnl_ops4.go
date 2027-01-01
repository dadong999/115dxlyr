package main

import (
	"encoding/binary"
)

// 家园(DNL)第四批操作码:
//   1924 工坊制作   1926 出售材料
// 对照 C# 参考实现(家园完整修复交付包 v1.5.0)Cn115DnlCraftHandler / Cn115DnlSellMaterialHandler。

// dnlLuckyChancePercent 是工坊制作的幸运概率(官方未见固定字段,C# 定 10%)。
const dnlLuckyChancePercent = 10

// dnlCraftAck 发 S1924: status=0 只回 1 字节 00;成功回 9 字节
// [1, u32 recipeNo, u32 bonusCount](第 2 个 u32 为 0 时客户端隐藏幸运格)。
func dnlCraftAck(env compatOpEnv, status byte, recipeNo, bonusCount uint32) error {
	if status == 0 {
		return env.send(1, 1924, []byte{0})
	}
	body := make([]byte, 9)
	body[0] = status
	binary.LittleEndian.PutUint32(body[1:5], recipeNo)
	binary.LittleEndian.PutUint32(body[5:9], bonusCount)
	return env.send(1, 1924, body)
}

// ---------------------------------------------------------------------------
// 1926 出售材料
// ---------------------------------------------------------------------------

// dnlSealPerItem 对照 Cn115DnlSellMaterialHandler.SealPerItem:
// PVF stackable/10332001/<id>.stk 的 [value] 出售单价。
var dnlSealPerItem = map[uint32]uint32{
	10332522: 3, 10332523: 3, 10332524: 8, 10332525: 8,
	10332526: 3, 10332527: 3, 10332528: 3, 10332529: 3,
	10332530: 5, 10332531: 5, 10332532: 5, 10332533: 3,
	10332534: 5, 10332535: 4, 10332536: 5, 10332537: 4,
	10332538: 4, 10332539: 15, 10332540: 10, 10332541: 12,
	10332542: 17,
}

// dnlSellPrice 返回家园材料的出售单价(默认 3 印章)。
func dnlSellPrice(item uint32) uint32 {
	if p, ok := dnlSealPerItem[item]; ok {
		return p
	}
	return 3
}
