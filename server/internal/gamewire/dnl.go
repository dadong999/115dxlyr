package gamewire

import (
	"encoding/binary"
	"fmt"
)

// 家园(Dungeon and Life, DNL)协议。字段布局对照 C# 参考实现
// (家园完整修复交付包 v1.5.0):DungeonLifeStateCn115 / Cn115Dnl*Handler。
//
// 家园是 56.7.15 的独立子系统,只在城镇场景内工作:进入家园城镇(town=136/150)
// 后服务端下发一批 cat0 初始化包,玩家在家园里的操作走 cat1 的 1908..1928。

const (
	// 服务端 -> 客户端通知(cat0)。
	DnlNpcListNotify  = 2074 // CN2074: NPC 对话进度 + 衣柜 + 好感
	DnlNpcSyncNotify  = 2075 // CN2075: 与 2074 共用客户端处理器,增量刷新
	DnlDailyMission   = 2076 // CN2076: 每日任务列表
	DnlSealBalance    = 2078 // CN2078: 生活印章余额(u32)
	DnlUnlockList     = 2079 // CN2079: 家园解锁位
	DnlFarmPlots      = 2082 // CN2082: 农田地块
	DnlDailyVisitor   = 2084 // CN2084: 当日随机访客(NPC + 访问委托)
	DnlMaterialBag    = 2086 // CN2086: 家园材料袋/种子袋/钓鱼袋
	DnlLearnedRecipe  = 2087 // CN2087: 已学工坊设计图
	DnlPlayPoint      = 2088 // CN2088: 行动点数(u32)
	// DnlMaterialBagCap 是 storage.cos 末档的材料袋格数。
	DnlMaterialBagCap = 240
)

// 家园材料袋 bagType(C# DungeonLifeStateCn115):
//   1 = 材料/食材/幸福之心(dungeonandlifeitem.cos [kinds] ingredient)
//   3 = 钓鱼
//   4 = 种子/农材
const (
	DnlBagTypeMaterial = 1
	DnlBagTypeFish     = 3
	DnlBagTypeSeed     = 4
)

// DnlMaterialBagFlag 对应 C# MaterialBagFlag:材料袋统一按满档 8(240 格)下发。
const DnlMaterialBagFlag byte = 8

// DnlBagSlot 是 CN2086 的一条 17 字节记录。
type DnlBagSlot struct {
	ItemID uint32
	Slot   byte // 材料袋按连续 0..N-1 编号(客户端 std::map 按 key 升序)
	Count  uint32
}

// DnlMaterialBagBody 组装 CN2086 包体:
//
//	u32 tag(=1) + u32 bagType + u8 flag + u32 count(@9) + count×17B 记录 + 零填充到 4 字节倍数
//
// 记录布局: u32 itemID, u8 slot, u32 count(@+5), 8B 0。
func DnlMaterialBagBody(bagType, flag byte, slots []DnlBagSlot) []byte {
	raw := 13 + len(slots)*17
	padded := (raw + 3) / 4 * 4
	body := make([]byte, padded)
	binary.LittleEndian.PutUint32(body[0:4], 1)
	binary.LittleEndian.PutUint32(body[4:8], uint32(bagType))
	body[8] = flag
	binary.LittleEndian.PutUint32(body[9:13], uint32(len(slots)))
	for i, s := range slots {
		at := 13 + i*17
		binary.LittleEndian.PutUint32(body[at:at+4], s.ItemID)
		body[at+4] = s.Slot
		binary.LittleEndian.PutUint32(body[at+5:at+9], s.Count)
	}
	return body
}

// DnlSealBalanceBody 是 CN2078 生活印章余额:前 4 字节 u32 余额,其余补零,
// 总长 8 字节同 C# US222 模板("E39C020000000000")。
func DnlSealBalanceBody(balance uint32) []byte {
	body := make([]byte, 8)
	binary.LittleEndian.PutUint32(body, balance)
	return body
}

// DnlPlayPointBody 是 CN2088 的 4 字节行动点数(官方默认 88)。
func DnlPlayPointBody(v uint32) []byte {
	body := make([]byte, 4)
	binary.LittleEndian.PutUint32(body, v)
	return body
}

// DnlDailyVisitorBody 是 CN2084 的 8 字节: u32 访客 NPC + u32 访问委托任务。
func DnlDailyVisitorBody(npcID, questID uint32) []byte {
	body := make([]byte, 8)
	binary.LittleEndian.PutUint32(body[0:4], npcID)
	binary.LittleEndian.PutUint32(body[4:8], questID)
	return body
}

// DnlDailyMissionBody 组装 CN2076 包体(16 字节,与官方 US229/CN2076 抓包同长):
//
//	u8 flag(1=全量 3 槽) + 3 对 (u8 key, u8 state)
//
// state 为当前进度数量,255 表示已领取完成。
func DnlDailyMissionBody(keys [3]uint32, states [3]int) []byte {
	body := make([]byte, 16)
	body[0] = 1
	for i := 0; i < 3; i++ {
		body[1+i*2] = byte(keys[i])
		state := states[i]
		if state >= 255 {
			state = 255
		} else if state < 0 {
			state = 0
		}
		body[2+i*2] = byte(state)
	}
	return body
}

// DnlLearnedRecipesBody 组装 CN2087(已学工坊设计图增量同步):
//
//	u32 groupType(=2) + u8 flag(0) + u32 count + count×17B (u32 recipeNo, u8 0, u32 v1=1, u32 v2=0, u32 v3=0)
func DnlLearnedRecipesBody(recipes []uint32) []byte {
	body := make([]byte, 9+len(recipes)*17)
	binary.LittleEndian.PutUint32(body[0:4], 2)
	body[4] = 0
	binary.LittleEndian.PutUint32(body[5:9], uint32(len(recipes)))
	for i, recipe := range recipes {
		at := 9 + i*17
		binary.LittleEndian.PutUint32(body[at:at+4], recipe)
		body[at+4] = 0
		binary.LittleEndian.PutUint32(body[at+5:at+9], 1)
		binary.LittleEndian.PutUint32(body[at+9:at+13], 0)
		binary.LittleEndian.PutUint32(body[at+13:at+17], 0)
	}
	return body
}

// DnlFarmPlot 是 CN2082 的一条地块记录。
type DnlFarmPlot struct {
	PlotID     uint32
	SeedItemID uint32
	MatureUnix uint32
	Boosted    bool
}

// DnlFarmPlotsBody 组装 CN2082 农田地块同步:
//
//	u8 count + count×(u32 plotID, u32 seedItemID, u32 matureUnix, u8 flag)
//
// flag 只在古德曼生长加速覆盖中的地块写 1,其余写 0。包体至少 16 字节并补到 4 字节倍数。
func DnlFarmPlotsBody(plots []DnlFarmPlot) []byte {
	raw := 1 + len(plots)*13
	length := 16
	if padded := (raw + 3) / 4 * 4; padded > length {
		length = padded
	}
	body := make([]byte, length)
	count := len(plots)
	if count > 255 {
		count = 255
	}
	body[0] = byte(count)
	off := 1
	for _, p := range plots {
		if off+13 > len(body) {
			break
		}
		binary.LittleEndian.PutUint32(body[off:off+4], p.PlotID)
		binary.LittleEndian.PutUint32(body[off+4:off+8], p.SeedItemID)
		binary.LittleEndian.PutUint32(body[off+8:off+12], p.MatureUnix)
		if p.Boosted {
			body[off+12] = 1
		}
		off += 13
	}
	return body
}

// DnlNpcRow 是 CN2074 单条 NPC 记录的真实字段。每条总长 24 + len(Unlocked):
//
//	off+0  u32 npcID
//	off+4  u8  今日送礼次数已用尽(1=用尽)
//	off+5  u16 好感(上限 200)
//	off+7  u8  代工委托状态(0 无 / 1 进行中 / 2 已到期待领取)
//	off+8  u32 委托开始 unix
//	off+12 u32 委托结束 unix
//	off+16 u8  商店标志(法茵 400001307 = 5)
//	off+17 u32 神秘商店货架 shopID(仅法茵)
//	off+21 u8  当前穿着 outfit
//	off+22 u8  已解锁额外服装数量 N
//	off+23.. N 个 outfit 字节
//	off+23+N u8 对话进度
type DnlNpcRow struct {
	NpcID          uint32
	GiftExhausted  bool
	Favor          uint16
	CommissionKind byte
	CommissionFrom uint32
	CommissionTo   uint32
	ShopFlag       byte
	SecretShopID   uint32
	Wearing        byte
	Unlocked       []byte
	Progress       byte
}

// DnlNpc 法茵(NPC 400001307):固定 type=5 商店标志,不写 outfit 列表。
const DnlNpcFaynID uint32 = 400001307

// DnlNpcListBody 组装 CN2074/CN2075 NPC 列表:
//
//	u8 count + count×(24+N 字节的记录)
//
// 调用方负责把法茵排在首位(C# 客户端按 [node+0x20]==5 优先命中法茵)。
func DnlNpcListBody(rows []DnlNpcRow) ([]byte, error) {
	if len(rows) == 0 || len(rows) > 200 {
		return nil, fmt.Errorf("invalid dnl npc list size %d", len(rows))
	}
	length := 1
	for _, r := range rows {
		length += 24 + len(r.Unlocked)
	}
	body := make([]byte, length)
	body[0] = byte(len(rows))
	off := 1
	for _, r := range rows {
		binary.LittleEndian.PutUint32(body[off:off+4], r.NpcID)
		if r.GiftExhausted {
			body[off+4] = 1
		}
		favor := r.Favor
		if favor > 200 {
			favor = 200
		}
		binary.LittleEndian.PutUint16(body[off+5:off+7], favor)
		body[off+7] = r.CommissionKind
		binary.LittleEndian.PutUint32(body[off+8:off+12], r.CommissionFrom)
		binary.LittleEndian.PutUint32(body[off+12:off+16], r.CommissionTo)
		body[off+16] = r.ShopFlag
		binary.LittleEndian.PutUint32(body[off+17:off+21], r.SecretShopID)
		body[off+21] = r.Wearing
		body[off+22] = byte(len(r.Unlocked))
		for i, o := range r.Unlocked {
			body[off+23+i] = o
		}
		body[off+23+len(r.Unlocked)] = r.Progress
		off += 24 + len(r.Unlocked)
	}
	return body, nil
}

// DnlDailyMissionKey 是一个每日任务 key 是否为收获类任务(20..31)。
func DnlDailyMissionKey(key byte) bool { return key >= 20 && key <= 31 }
