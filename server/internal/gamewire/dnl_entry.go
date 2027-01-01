package gamewire

import (
	"encoding/binary"
	"encoding/hex"
	"sync"
)

// 家园城镇入口初始化包(cat0)。对照 C# 参考实现(家园完整修复交付包 v1.5.0)
// DungeonLifeStateCn115.VillageEntryPackets / BuildOwnTownLayout /
// Cn115DnlThemeUnlocks.BuildUnlockBody。
const (
	// DnlEntryState 是 CN2077 进家园固定状态包(8 字节 [1,0,0,0,0,0,0,0])。
	DnlEntryState = 2077
	// DnlOwnTown 是 CN2081 全量家园布局(主题 + 建筑列表 + 装饰列表 + 采集点位 + 刷新时间戳)。
	DnlOwnTown = 2081
)

// dnlOwnTownTemplateHex 是官方抓包的 CN2081 模板(928 字节):
//
//	0..8   i64 0
//	8..20  u32 background, weather, tile
//	20..24 u32 建筑数量(模板 10)
//	24..   10 条 25 字节建筑记录 (u32 type, u32 x, u32 y, u32 level, 9 字节附加)
//	274..  u32 装饰数量(模板 30), 之后 装饰×20B
//	878..  u8 c1(14), u8 wave?, u8 采集数量(7), 采集×3B, u32 下次刷新 unix 秒, 尾部
const dnlOwnTownTemplateHex = "" +
	"0000000000000000090000000A0000000A0000000A000000060000000A00000000000000010000000000000000000000" +
	"000100000019000000010000000400000000000000000000000002000000100000000600000004000000000000000000" +
	"000000050000000900000002000000140000000000000000000000001500000016000000080000000400000000000000" +
	"000000000014000000180000000800000004000000000000000000000000040000001D00000000000000040000000000" +
	"000000000000000300000011000000020000000400000000000000000000000008000000160000000000000001000000" +
	"000000000000000000070000001200000000000000010000000000000000000000001E00000016000000200000000300" +
	"000000000000000000001600000001000000090000000000000000000000160000000900000001000000000000000000" +
	"00001800000005000000060000000000000000000000180000001D000000050000000000000000000000160000000400" +
	"00000900000000000000000000001600000007000000090000000000000000000000160000000A000000090000000000" +
	"000000000000160000000D00000009000000000000000000000016000000140000000900000000000000000000001600" +
	"000017000000090000000000000000000000160000001A00000009000000000000000000000016000000220000000000" +
	"000000000000000000001600000019000000000000000000000000000000160000001500000000000000000000000000" +
	"000016000000110000000000000000000000000000001600000018000000020000000000000000000000160000001000" +
	"00000300000000000000000000001600000014000000080000000000000000000000160000001A000000070000000000" +
	"000000000000180000000E00000007000000000000000000000018000000110000000100000000000000000000000F00" +
	"00001500000003000000000000000000000025000000020000000900000000000000000000001C0000000C0000000600" +
	"000000000000000000001500000017000000070000000000000000000000050000000F00000004000000000000000000" +
	"000019000000180000000900000000000000000000001000000018000000030000000000000000000000160000000700" +
	"00000400000000000000000000000E0102030405060708090A0B0C0E0F01070004000104000305000404000502000604" +
	"000A02009B24326B0000000000000000"

var (
	dnlOwnTownOnce sync.Once
	dnlOwnTownTpl  []byte
)

// DnlOwnTownTemplate 返回 CN2081 官方模板的只读副本。
func DnlOwnTownTemplate() []byte {
	dnlOwnTownOnce.Do(func() {
		raw, err := hex.DecodeString(dnlOwnTownTemplateHex)
		if err != nil {
			raw = nil
		}
		dnlOwnTownTpl = raw
	})
	return append([]byte(nil), dnlOwnTownTpl...)
}

// DnlOwnTownBuilding 是一条 25 字节建筑记录的字段部分。
type DnlOwnTownBuilding struct {
	Type  uint32
	X     uint32
	Y     uint32
	Level uint32
}

// DnlOwnTownDecoration 是一条 20 字节装饰记录 (u32 index, u32 x, u32 y, 8B 0)。
type DnlOwnTownDecoration struct {
	Index uint32
	X     uint32
	Y     uint32
}

// DnlOwnTownParams 是重排 CN2081 所需的角色家园状态。
type DnlOwnTownParams struct {
	Background int
	Weather    int
	Tile       int
	// Buildings 是下发的完整建筑列表(泉水 type=5 排首位,随后是玩家建筑)。
	Buildings []DnlOwnTownBuilding
	// Decorations 是玩家已摆放的装饰物件。
	Decorations []DnlOwnTownDecoration
	// WaveNext 是采集物下次刷新的绝对 Unix 秒(写入尾部时间戳字段)。
	WaveNext uint32
	// Collected 是本波已采点位(slot -> true),下发时从采集列表剔除。
	Collected map[byte]bool
}

// DnlOwnTownBody 组装 CN2081 包体,对照 C# BuildOwnTownLayout + ApplySavedTheme:
//   - 建筑列表按模板里同类型记录的格式重排(type/x/y/level 覆盖前 16 字节);
//   - 装饰列表整体替换为玩家已摆放的物件;
//   - 尾部保留模板内容,并按尾部相对偏移写入采集刷新时间戳;
//   - 本波已采点位从采集列表剔除(跨波自动恢复);
//   - 第 8/12/16 字节分别写入 background/weather/tile。
func DnlOwnTownBody(p DnlOwnTownParams) []byte {
	tpl := DnlOwnTownTemplate()
	if len(tpl) < 275 {
		return tpl
	}
	const recSize = 25
	const listStart = 24
	listEnd := listStart + 10*recSize
	decoCount := int(binary.LittleEndian.Uint32(tpl[listEnd : listEnd+4]))
	afterDeco := listEnd + 4 + decoCount*20
	if afterDeco > len(tpl) {
		afterDeco = len(tpl)
	}
	templates := make(map[uint32][]byte, 10)
	for i := 0; i < 10; i++ {
		off := listStart + i*recSize
		t := binary.LittleEndian.Uint32(tpl[off : off+4])
		if _, ok := templates[t]; !ok {
			rec := make([]byte, recSize)
			copy(rec, tpl[off:off+recSize])
			templates[t] = rec
		}
	}
	makeRec := func(typ, x, y, lv uint32) []byte {
		var rec []byte
		if t, ok := templates[typ]; ok {
			rec = append([]byte(nil), t...)
		} else if t, ok := templates[1]; ok {
			rec = append([]byte(nil), t...)
		} else {
			rec = make([]byte, recSize)
		}
		binary.LittleEndian.PutUint32(rec[0:4], typ)
		binary.LittleEndian.PutUint32(rec[4:8], x)
		binary.LittleEndian.PutUint32(rec[8:12], y)
		binary.LittleEndian.PutUint32(rec[12:16], lv)
		return rec
	}

	recs := make([][]byte, 0, len(p.Buildings))
	for _, b := range p.Buildings {
		if len(recs) >= 200 {
			break
		}
		recs = append(recs, makeRec(b.Type, b.X, b.Y, b.Level))
	}
	newListEnd := listStart + len(recs)*recSize
	decos := p.Decorations
	tailLen := len(tpl) - afterDeco
	result := make([]byte, newListEnd+4+len(decos)*20+tailLen)
	copy(result[0:listStart], tpl[0:listStart])
	binary.LittleEndian.PutUint32(result[20:24], uint32(len(recs)))
	for i, rec := range recs {
		copy(result[listStart+i*recSize:listStart+(i+1)*recSize], rec)
	}
	binary.LittleEndian.PutUint32(result[newListEnd:newListEnd+4], uint32(len(decos)))
	dOff := newListEnd + 4
	for _, d := range decos {
		binary.LittleEndian.PutUint32(result[dOff:dOff+4], d.Index)
		binary.LittleEndian.PutUint32(result[dOff+4:dOff+8], d.X)
		binary.LittleEndian.PutUint32(result[dOff+8:dOff+12], d.Y)
		binary.LittleEndian.PutUint32(result[dOff+12:dOff+16], 0)
		binary.LittleEndian.PutUint32(result[dOff+16:dOff+20], 0)
		dOff += 20
	}
	tailStart := newListEnd + 4 + len(decos)*20
	copy(result[tailStart:], tpl[afterDeco:])

	// 采集物下次刷新绝对 Unix 秒时间戳:模板偏移 916,按尾部相对偏移重定位。
	const templateTimestampOffset = 916
	if templateTimestampOffset+4 <= len(tpl) && afterDeco <= templateTimestampOffset {
		origTs := binary.LittleEndian.Uint32(tpl[templateTimestampOffset : templateTimestampOffset+4])
		if origTs >= 1600000000 && origTs <= 2000000000 {
			relInTail := templateTimestampOffset - afterDeco
			dst := tailStart + relInTail
			if dst+4 <= len(result) {
				binary.LittleEndian.PutUint32(result[dst:dst+4], p.WaveNext)
			}
		}
	}

	// 本波已采点位从下发列表剔除:客户端重铺场景/换外观/移动建筑时不会复活已采点位。
	items, relCntPos, relTsPos := dnlGatherTemplateItems(tpl, afterDeco)
	if len(items) > 0 && relTsPos+4 <= len(tpl)-afterDeco {
		alive := make([]dnlGatherItem, 0, len(items))
		for _, it := range items {
			if !p.Collected[it.Slot] {
				alive = append(alive, it)
			}
		}
		if len(alive) != len(items) {
			dstCntPos := tailStart + relCntPos
			relTailRest := relTsPos + 4
			restLen := len(tpl) - afterDeco - relTailRest
			if dstCntPos > tailStart && restLen >= 0 {
				newLen := dstCntPos + 1 + len(alive)*3 + 4 + restLen
				rebuilt := make([]byte, newLen)
				copy(rebuilt, result[:dstCntPos])
				rebuilt[dstCntPos] = byte(len(alive))
				cur := dstCntPos + 1
				for _, it := range alive {
					rebuilt[cur] = it.Slot
					rebuilt[cur+1] = it.Type
					rebuilt[cur+2] = it.Extra
					cur += 3
				}
				binary.LittleEndian.PutUint32(rebuilt[cur:cur+4], p.WaveNext)
				cur += 4
				copy(rebuilt[cur:], tpl[afterDeco+relTailRest:])
				result = rebuilt
			}
		}
	}

	// ApplySavedTheme: 第 8/12/16 字节分别是 背景/天气/地面。
	if len(result) >= 20 {
		binary.LittleEndian.PutUint32(result[8:12], uint32(p.Background))
		binary.LittleEndian.PutUint32(result[12:16], uint32(p.Weather))
		binary.LittleEndian.PutUint32(result[16:20], uint32(p.Tile))
	}
	return result
}

// dnlGatherItem 是 CN2081 尾部采集列表的一项 (slot, typeId, extra)。
type dnlGatherItem struct {
	Slot  byte
	Type  byte
	Extra byte
}

// dnlGatherTemplateItems mirrors ReadGatherTemplateItems:解析模板尾部采集列表。
func dnlGatherTemplateItems(tpl []byte, afterDeco int) ([]dnlGatherItem, int, int) {
	if len(tpl) == 0 || afterDeco < 0 || afterDeco >= len(tpl) {
		return nil, 0, 0
	}
	c1 := int(tpl[afterDeco])
	relWave := 1 + c1
	relCnt := relWave + 1
	if afterDeco+relCnt >= len(tpl) {
		return nil, relCnt, 0
	}
	gc := int(tpl[afterDeco+relCnt])
	itemStart := afterDeco + relCnt + 1
	relTs := relCnt + 1 + gc*3
	if afterDeco+relTs > len(tpl) {
		return nil, relCnt, 0
	}
	items := make([]dnlGatherItem, 0, gc)
	for i := 0; i < gc; i++ {
		o := itemStart + i*3
		items = append(items, dnlGatherItem{Slot: tpl[o], Type: tpl[o+1], Extra: tpl[o+2]})
	}
	return items, relCnt, relTs
}

// DnlUnlockBody 组装 CN2079 主题解锁列表(三段顺序:地面/背景/天气特效):
//
//	u8 count + ids..., u8 count + ids..., u8 count + ids...
//
// 初始未购买时三段全空(00 00 00)。
func DnlUnlockBody(tiles, backgrounds, effects []byte) []byte {
	body := make([]byte, 0, 3+len(tiles)+len(backgrounds)+len(effects))
	body = append(body, byte(len(tiles)))
	body = append(body, tiles...)
	body = append(body, byte(len(backgrounds)))
	body = append(body, backgrounds...)
	body = append(body, byte(len(effects)))
	body = append(body, effects...)
	return body
}

// DnlEntryStateBody 是 CN2077 进家园固定 8 字节状态包。
func DnlEntryStateBody() []byte {
	return []byte{1, 0, 0, 0, 0, 0, 0, 0}
}
