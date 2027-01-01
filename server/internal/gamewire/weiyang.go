package gamewire

import (
	"encoding/binary"
	"fmt"
)

// ---------------------------------------------------------------------------
// 云上长安 (未央幻境) 协议编解码。
//
// 对照 C# DNF115CN.Protocol.Game.WeiyangCraftCn115 / WeiyangCn115:
//   C1784 辟邪玉合成 (Compound)        C1785 辟邪玉封印 (Sealing)
//   C1823 司南合成 (CompassCompound)   C1824 司南融合 (CompassFusion)
//   C1783 司南动作 (CompassAction)     C1892 司南赞助 (CompassFunding)
//
// 应答形状:
//   成功: [1, i32 error(0), i32 slot] 补齐到 16 字节
//   失败: [0, u16 error] 补齐到 16 字节
// ---------------------------------------------------------------------------

const (
	WeiyangCompoundOp        uint16 = 1784
	WeiyangSealingOp         uint16 = 1785
	WeiyangCompassCompoundOp uint16 = 1823
	WeiyangCompassFusionOp   uint16 = 1824
	WeiyangCompassActionOp   uint16 = 1783
	WeiyangCompassFundingOp  uint16 = 1892
)

// WeiyangCompoundRequest 是 C1784 的请求体。
type WeiyangCompoundRequest struct {
	Prefix       byte
	CostMode     byte
	FirstSlot    int32
	FirstItem    uint32
	SecondSlot   int32
	SecondItem   uint32
	MaterialSlot int32
}

// ParseWeiyangCompound 对照 WeiyangCraftCn115.ParseCompound。
func ParseWeiyangCompound(body []byte) (WeiyangCompoundRequest, error) {
	if (len(body) != 22 && len(body) != 24) || body[1] > 1 {
		return WeiyangCompoundRequest{}, fmt.Errorf("invalid weiyang compound request")
	}
	return WeiyangCompoundRequest{
		Prefix:       body[0],
		CostMode:     body[1],
		FirstSlot:    int32(binary.LittleEndian.Uint32(body[2:6])),
		FirstItem:    binary.LittleEndian.Uint32(body[6:10]),
		SecondSlot:   int32(binary.LittleEndian.Uint32(body[10:14])),
		SecondItem:   binary.LittleEndian.Uint32(body[14:18]),
		MaterialSlot: int32(binary.LittleEndian.Uint32(body[18:22])),
	}, nil
}

// BuildWeiyangCompound 对照 WeiyangCraftCn115.BuildCompound(prefix 清 0)。
func BuildWeiyangCompound(r WeiyangCompoundRequest) []byte {
	b := make([]byte, 22)
	b[0] = r.Prefix
	b[1] = r.CostMode
	binary.LittleEndian.PutUint32(b[2:6], uint32(r.FirstSlot))
	binary.LittleEndian.PutUint32(b[6:10], r.FirstItem)
	binary.LittleEndian.PutUint32(b[10:14], uint32(r.SecondSlot))
	binary.LittleEndian.PutUint32(b[14:18], r.SecondItem)
	binary.LittleEndian.PutUint32(b[18:22], uint32(r.MaterialSlot))
	return b
}

// WeiyangSealingRequest 是 C1785 的请求体。
type WeiyangSealingRequest struct {
	Prefix       byte
	Slot         int32
	Item         uint32
	MaterialSlot int32
}

// ParseWeiyangSealing 对照 WeiyangCraftCn115.ParseSealing。
func ParseWeiyangSealing(body []byte) (WeiyangSealingRequest, error) {
	if len(body) != 13 && len(body) != 16 {
		return WeiyangSealingRequest{}, fmt.Errorf("invalid weiyang sealing request")
	}
	return WeiyangSealingRequest{
		Prefix:       body[0],
		Slot:         int32(binary.LittleEndian.Uint32(body[1:5])),
		Item:         binary.LittleEndian.Uint32(body[5:9]),
		MaterialSlot: int32(binary.LittleEndian.Uint32(body[9:13])),
	}, nil
}

// BuildWeiyangSealing 对照 WeiyangCraftCn115.BuildSealing。
func BuildWeiyangSealing(r WeiyangSealingRequest) []byte {
	b := make([]byte, 13)
	b[0] = r.Prefix
	binary.LittleEndian.PutUint32(b[1:5], uint32(r.Slot))
	binary.LittleEndian.PutUint32(b[5:9], r.Item)
	binary.LittleEndian.PutUint32(b[9:13], uint32(r.MaterialSlot))
	return b
}

// WeiyangCompassInput 是一项司南输入(格位 + 物品号)。
type WeiyangCompassInput struct {
	Slot int32
	Item uint32
}

// WeiyangCompassCompoundRequest 是 C1823 的请求体(四个司南合成)。
type WeiyangCompassCompoundRequest struct {
	Prefix byte
	Inputs [4]WeiyangCompassInput
}

// ParseWeiyangCompassCompound 对照 WeiyangCraftCn115.ParseCompassCompound。
func ParseWeiyangCompassCompound(body []byte) (WeiyangCompassCompoundRequest, error) {
	if len(body) != 33 && len(body) != 48 {
		return WeiyangCompassCompoundRequest{}, fmt.Errorf("invalid weiyang compass compound request")
	}
	out := WeiyangCompassCompoundRequest{Prefix: body[0]}
	for i := 0; i < 4; i++ {
		off := 1 + i*8
		out.Inputs[i] = WeiyangCompassInput{
			Slot: int32(binary.LittleEndian.Uint32(body[off : off+4])),
			Item: binary.LittleEndian.Uint32(body[off+4 : off+8]),
		}
	}
	return out, nil
}

// BuildWeiyangCompassCompound 对照 WeiyangCraftCn115.BuildCompassCompound。
func BuildWeiyangCompassCompound(r WeiyangCompassCompoundRequest) []byte {
	b := make([]byte, 33)
	b[0] = r.Prefix
	for i, in := range r.Inputs {
		off := 1 + i*8
		binary.LittleEndian.PutUint32(b[off:off+4], uint32(in.Slot))
		binary.LittleEndian.PutUint32(b[off+4:off+8], in.Item)
	}
	return b
}

// WeiyangCompassFusionRequest 是 C1824 的请求体(司南与材料/辟邪玉融合)。
type WeiyangCompassFusionRequest struct {
	Prefix       byte
	Slot         int32
	Item         uint32
	MaterialSlot int32
	Tail         int32 // 0 = 主背包材料, 47 = 辟邪玉背包
}

// ParseWeiyangCompassFusion 对照 WeiyangCraftCn115.ParseCompassFusion。
func ParseWeiyangCompassFusion(body []byte) (WeiyangCompassFusionRequest, error) {
	if len(body) != 17 && len(body) != 32 {
		return WeiyangCompassFusionRequest{}, fmt.Errorf("invalid weiyang compass fusion request")
	}
	return WeiyangCompassFusionRequest{
		Prefix:       body[0],
		Slot:         int32(binary.LittleEndian.Uint32(body[1:5])),
		Item:         binary.LittleEndian.Uint32(body[5:9]),
		MaterialSlot: int32(binary.LittleEndian.Uint32(body[9:13])),
		Tail:         int32(binary.LittleEndian.Uint32(body[13:17])),
	}, nil
}

// BuildWeiyangCompassFusion 对照 WeiyangCraftCn115.BuildCompassFusion。
func BuildWeiyangCompassFusion(r WeiyangCompassFusionRequest) []byte {
	b := make([]byte, 17)
	b[0] = r.Prefix
	binary.LittleEndian.PutUint32(b[1:5], uint32(r.Slot))
	binary.LittleEndian.PutUint32(b[5:9], r.Item)
	binary.LittleEndian.PutUint32(b[9:13], uint32(r.MaterialSlot))
	binary.LittleEndian.PutUint32(b[13:17], uint32(r.Tail))
	return b
}

// WeiyangCraftResult 组装制作成功应答: 16 字节 [1, i32 error, i32 slot, 0...]。
func WeiyangCraftResult(errorCode, slot int32) []byte {
	b := make([]byte, 16)
	b[0] = 1
	binary.LittleEndian.PutUint32(b[1:5], uint32(errorCode))
	binary.LittleEndian.PutUint32(b[5:9], uint32(slot))
	return b
}

// WeiyangCraftFailure 组装制作失败应答: 16 字节 [0, u16 error, 0...]。
func WeiyangCraftFailure(code uint16) []byte {
	b := make([]byte, 16)
	binary.LittleEndian.PutUint16(b[1:3], code)
	return b
}

// WeiyangUpdate 组装 cat0 op14 的物品增量行:
//   216 字节 = [space, u16 count=1, 212 字节状态(前 2 字节写 slot)]。
// 对照 WeiyangCraftCn115.Update。
func WeiyangUpdate(space byte, slot int16, core []byte) ([]byte, error) {
	if (space != 0 && space != 47 && space != 48) || len(core) != 212 {
		return nil, fmt.Errorf("invalid weiyang craft delta")
	}
	b := make([]byte, 216)
	b[0] = space
	binary.LittleEndian.PutUint16(b[1:3], 1)
	copy(b[3:], core)
	binary.LittleEndian.PutUint16(b[3:5], uint16(slot))
	return b, nil
}

// WeiyangRemovedCore 构造"物品已移除"的 212 字节状态(template = 0xFFFFFFFF)。
func WeiyangRemovedCore(slot int16) []byte {
	core := make([]byte, 212)
	binary.LittleEndian.PutUint16(core[0:2], uint16(slot))
	binary.LittleEndian.PutUint32(core[2:6], ^uint32(0))
	return core
}

// WeiyangCompassActionRequest 是 C1783 的请求体(司南选择/启用)。
type WeiyangCompassActionRequest struct {
	Prefix byte
	Mode   int8
	Slot   int32
}

// ParseWeiyangCompassAction 对照 WeiyangCn115.ParseAction: mode 0..2。
func ParseWeiyangCompassAction(body []byte) (WeiyangCompassActionRequest, error) {
	if len(body) != 6 && len(body) != 8 {
		return WeiyangCompassActionRequest{}, fmt.Errorf("invalid weiyang compass action length")
	}
	mode := int8(body[1])
	if mode < 0 || mode > 2 {
		return WeiyangCompassActionRequest{}, fmt.Errorf("unknown weiyang compass action")
	}
	return WeiyangCompassActionRequest{
		Prefix: body[0],
		Mode:   mode,
		Slot:   int32(binary.LittleEndian.Uint32(body[2:6])),
	}, nil
}

// WeiyangCompassResult 组装 C1783 应答: 10 字节 [1, i32 error, u8 mode, i32 slot]。
func WeiyangCompassResult(errorCode int32, mode int8, slot int32) []byte {
	b := make([]byte, 10)
	b[0] = 1
	binary.LittleEndian.PutUint32(b[1:5], uint32(errorCode))
	b[5] = byte(mode)
	binary.LittleEndian.PutUint32(b[6:10], uint32(slot))
	return b
}

// WeiyangCompassFailure 组装 C1783 失败应答: 3 字节 [0, u16 code]。
func WeiyangCompassFailure(code uint16) []byte {
	b := make([]byte, 3)
	binary.LittleEndian.PutUint16(b[1:3], code)
	return b
}

// WeiyangRunStateBody 组装 C1918 云上长安楼层状态: 18 字节
// [8字节选项, u8 普通司南数, u8 跟从数, u32 层数, u32 尾部]。
func WeiyangRunStateBody(options [8]byte, common, follower byte, floor, tail uint32) []byte {
	b := make([]byte, 18)
	copy(b[0:8], options[:])
	b[8] = common
	b[9] = follower
	binary.LittleEndian.PutUint32(b[10:14], floor)
	binary.LittleEndian.PutUint32(b[14:18], tail)
	return b
}
