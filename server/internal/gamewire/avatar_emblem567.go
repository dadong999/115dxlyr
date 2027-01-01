package gamewire

import (
	"encoding/binary"
	"fmt"
)

// ---------------------------------------------------------------------------
// C202 AvatarDisjointCn115
// ---------------------------------------------------------------------------

type AvatarDisjointRequest struct {
	Slot uint16
	Item uint32
}

type AvatarDisjointReward struct {
	Slot  uint16
	Item  uint32
	Count uint32
}

func ParseAvatarDisjoint(body []byte) (AvatarDisjointRequest, error) {
	var out AvatarDisjointRequest
	if len(body) != 8 || body[6] != 0 || body[7] != 0 {
		return out, fmt.Errorf("invalid avatar disjoint request")
	}
	out.Slot = binary.LittleEndian.Uint16(body)
	out.Item = binary.LittleEndian.Uint32(body[2:])
	if out.Slot > 32767 || out.Item == 0 || out.Item > 0x7fffffff {
		return out, fmt.Errorf("invalid avatar identity")
	}
	return out, nil
}

func AvatarDisjointSuccess(sourceSlot uint16, rewards []AvatarDisjointReward) ([]byte, error) {
	if sourceSlot > 32767 || len(rewards) == 0 || len(rewards) > 64 {
		return nil, fmt.Errorf("invalid avatar disjoint rewards")
	}
	seen := map[uint16]bool{}
	for _, r := range rewards {
		if r.Slot > 32767 || r.Item == 0 || r.Item > 0x7fffffff || r.Count == 0 || seen[r.Slot] {
			return nil, fmt.Errorf("invalid avatar disjoint reward")
		}
		seen[r.Slot] = true
	}
	n := (5 + len(rewards)*10 + 7) / 8 * 8
	b := make([]byte, n)
	b[0] = 1
	binary.LittleEndian.PutUint16(b[1:], sourceSlot)
	binary.LittleEndian.PutUint16(b[3:], uint16(len(rewards)))
	for i, r := range rewards {
		off := 5 + i*10
		binary.LittleEndian.PutUint16(b[off:], r.Slot)
		binary.LittleEndian.PutUint32(b[off+2:], r.Item)
		binary.LittleEndian.PutUint32(b[off+6:], r.Count)
	}
	return b, nil
}

func AvatarDisjointFailure(code uint16) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint16(b[1:], code)
	return b
}

// ---------------------------------------------------------------------------
// C1722 EquipmentInheritCn115
// ---------------------------------------------------------------------------

type InheritItem struct {
	Space    byte
	Slot     int16
	Template uint32
}

type InheritEntry struct {
	Index     int
	A, B      InheritItem
	Flags     uint16
	Variant   byte
	CostItem  uint32
	Extension int32
}

type InheritRequest struct {
	OpaquePrefix byte
	Mode         byte
	Entries      []InheritEntry
	OpaqueTail   uint32
}

func ParseEquipmentInheritance(body []byte) (InheritRequest, error) {
	var out InheritRequest
	if len(body) != 528 {
		return out, fmt.Errorf("invalid inheritance batch extent")
	}
	for _, v := range body[524:] {
		if v != 0 {
			return out, fmt.Errorf("invalid inheritance padding")
		}
	}
	for i := 0; i < 14; i++ {
		src := body[2+i*37 : 2+(i+1)*37]
		aTmpl := binary.LittleEndian.Uint32(src[2:])
		bTmpl := binary.LittleEndian.Uint32(src[20:])
		if aTmpl == 0 && bTmpl == 0 {
			continue
		}
		if aTmpl == 0 || bTmpl == 0 {
			return out, fmt.Errorf("incomplete inheritance pair")
		}
		entry := InheritEntry{
			Index: i,
			A: InheritItem{
				Space:    src[31],
				Slot:     int16(binary.LittleEndian.Uint16(src[0:])),
				Template: aTmpl,
			},
			B: InheritItem{
				Space:    src[32],
				Slot:     int16(binary.LittleEndian.Uint16(src[18:])),
				Template: bTmpl,
			},
			Flags:     binary.LittleEndian.Uint16(src[24:]),
			Variant:   src[26],
			CostItem:  binary.LittleEndian.Uint32(src[27:]),
			Extension: int32(binary.LittleEndian.Uint32(src[33:])),
		}
		out.Entries = append(out.Entries, entry)
	}
	if len(out.Entries) == 0 {
		return out, fmt.Errorf("empty inheritance batch")
	}
	out.OpaquePrefix = body[0]
	out.Mode = body[1]
	out.OpaqueTail = binary.LittleEndian.Uint32(body[520:])
	return out, nil
}

type InheritResultItem struct {
	Index int
	Item  InheritItem
}

func EquipmentInheritSuccess(rows []InheritResultItem, opaquePrefix uint32, mode byte) ([]byte, error) {
	if len(rows) == 0 || len(rows) > 14 || mode > 3 {
		return nil, fmt.Errorf("invalid inheritance result")
	}
	seen := map[int]bool{}
	for _, r := range rows {
		if r.Index < 0 || r.Index >= 14 || seen[r.Index] || r.Item.Slot < 0 ||
			r.Item.Template == 0 || r.Item.Template == 0xffffffff ||
			(r.Item.Space != 0 && r.Item.Space != 3) {
			return nil, fmt.Errorf("invalid inheritance result row")
		}
		seen[r.Index] = true
	}
	b := make([]byte, 104)
	b[0] = 1
	binary.LittleEndian.PutUint32(b[1:], opaquePrefix)
	b[5] = mode
	for i := 0; i < 14; i++ {
		d := b[6+i*7 : 6+(i+1)*7]
		binary.LittleEndian.PutUint16(d, uint16(0xffff)) // int16 -1
		d[6] = 50
	}
	for _, r := range rows {
		d := b[6+r.Index*7 : 6+(r.Index+1)*7]
		binary.LittleEndian.PutUint16(d, uint16(r.Item.Slot))
		binary.LittleEndian.PutUint32(d[2:], r.Item.Template)
		d[6] = r.Item.Space
	}
	return b, nil
}

func EquipmentInheritFailure(err uint16) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint16(b[1:], err)
	return b
}

// ---------------------------------------------------------------------------
// C2408 EmblemDisjointCn115
// ---------------------------------------------------------------------------

type EmblemDisjointSource struct {
	Slot  uint32
	Item  uint32
	Count uint32
}

func ParseEmblemDisjoint(body []byte) ([]EmblemDisjointSource, error) {
	if len(body) < 16 || len(body)%16 != 0 {
		return nil, fmt.Errorf("invalid emblem disjoint size")
	}
	n := int(body[0])
	num2 := 1 + n*12
	if n == 0 || n > 56 || len(body) != (num2+15)/16*16 {
		return nil, fmt.Errorf("invalid emblem disjoint count or padding")
	}
	out := make([]EmblemDisjointSource, n)
	seen := map[uint32]bool{}
	for i := 0; i < n; i++ {
		src := body[1+i*12:]
		s := EmblemDisjointSource{
			Slot:  binary.LittleEndian.Uint32(src),
			Item:  binary.LittleEndian.Uint32(src[4:]),
			Count: binary.LittleEndian.Uint32(src[8:]),
		}
		if s.Slot > 32767 || s.Item == 0 || s.Item > 0x7fffffff || s.Count == 0 || seen[s.Slot] {
			return nil, fmt.Errorf("invalid emblem disjoint source")
		}
		seen[s.Slot] = true
		out[i] = s
	}
	return out, nil
}

type EmblemReward struct {
	Item  uint32
	Count uint32
}

func EmblemDisjointSuccess(rewards []EmblemReward) ([]byte, error) {
	if len(rewards) == 0 || len(rewards) > 2 {
		return nil, fmt.Errorf("invalid emblem disjoint rewards")
	}
	seen := map[uint32]bool{}
	for _, r := range rewards {
		if r.Item == 0 || r.Count == 0 || seen[r.Item] {
			return nil, fmt.Errorf("invalid emblem disjoint reward")
		}
		seen[r.Item] = true
	}
	b := make([]byte, (5+len(rewards)*8+7)/8*8)
	b[0] = 1
	binary.LittleEndian.PutUint32(b[1:], uint32(len(rewards)))
	for i, r := range rewards {
		binary.LittleEndian.PutUint32(b[5+i*8:], r.Item)
		binary.LittleEndian.PutUint32(b[9+i*8:], r.Count)
	}
	return b, nil
}

func EmblemDisjointFailure(code uint16) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint16(b[1:], code)
	return b
}

// ---------------------------------------------------------------------------
// C2409 EmblemUpgradeCn115 (+ N2909)
// ---------------------------------------------------------------------------

type EmblemUpgradeRequest struct {
	Opaque       byte
	Mode         uint32
	Slot         uint32
	Item         uint32
	MaterialSlot uint32
	Material     uint32
	SecondSlot   uint32
	SecondItem   uint32
}

func ParseEmblemUpgrade(body []byte) (EmblemUpgradeRequest, error) {
	var out EmblemUpgradeRequest
	if len(body) != 32 || body[29] != 0 || body[30] != 0 || body[31] != 0 {
		return out, fmt.Errorf("invalid emblem upgrade frame")
	}
	out = EmblemUpgradeRequest{
		Opaque:       body[0],
		Mode:         binary.LittleEndian.Uint32(body[1:]),
		Slot:         binary.LittleEndian.Uint32(body[5:]),
		Item:         binary.LittleEndian.Uint32(body[9:]),
		MaterialSlot: binary.LittleEndian.Uint32(body[13:]),
		Material:     binary.LittleEndian.Uint32(body[17:]),
		SecondSlot:   binary.LittleEndian.Uint32(body[21:]),
		SecondItem:   binary.LittleEndian.Uint32(body[25:]),
	}
	if out.Mode > 1 || out.Slot > 32767 || out.MaterialSlot > 32767 ||
		out.Item == 0 || out.Item > 0x7fffffff ||
		out.Material == 0 || out.Material > 0x7fffffff {
		return out, fmt.Errorf("invalid emblem upgrade fields")
	}
	if out.Mode == 1 && (out.SecondSlot > 32767 || out.SecondItem == 0 || out.SecondItem > 0x7fffffff) {
		return out, fmt.Errorf("invalid emblem special upgrade fields")
	}
	return out, nil
}

func EmblemUpgradeSuccess(upgraded bool, item uint32) ([]byte, error) {
	if item == 0 || item > 0x7fffffff {
		return nil, fmt.Errorf("invalid emblem upgrade item")
	}
	b := make([]byte, 16)
	b[0] = 1
	if upgraded {
		b[5] = 1
	}
	binary.LittleEndian.PutUint32(b[6:], item)
	return b, nil
}

func EmblemUpgradeFailure(code uint16) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint16(b[1:], code)
	return b
}

func EmblemUpgradeProgress(values [][2]uint32) ([]byte, error) {
	if len(values) != 3 {
		return nil, fmt.Errorf("invalid emblem progress vector")
	}
	b := make([]byte, 24)
	seen := map[uint32]bool{}
	for i, v := range values {
		if v[0] == 0 || seen[v[0]] {
			return nil, fmt.Errorf("invalid emblem progress grade")
		}
		seen[v[0]] = true
		binary.LittleEndian.PutUint32(b[i*8:], v[0])
		binary.LittleEndian.PutUint32(b[i*8+4:], v[1])
	}
	return b, nil
}

// ---------------------------------------------------------------------------
// C2410/C2411/N2911 SymbolEmblemResonanceCn115
// ---------------------------------------------------------------------------

const (
	SymbolResonanceStartOp   = 2410
	SymbolResonanceAttemptOp = 2411
	SymbolResonanceNotice    = 2911
	SymbolResonanceBoardSize = 136
	SymbolResonanceWireSize  = 144
	SymbolResonanceCardCount = 10
)

type SymbolResonanceStartRequest struct {
	Opaque   byte
	Reserved uint32
}

type SymbolResonanceAttemptRequest struct {
	Opaque         byte
	CardIndex      uint32
	InventorySlot  int32
	MaterialItemID uint32
}

type SymbolResonanceCard struct {
	SymbolType byte
	Rate       uint32
}

func ParseSymbolResonanceStart(body []byte) (SymbolResonanceStartRequest, error) {
	var out SymbolResonanceStartRequest
	if len(body) != 16 {
		return out, fmt.Errorf("invalid symbol resonance start frame")
	}
	out.Opaque = body[0]
	out.Reserved = binary.LittleEndian.Uint32(body[1:])
	return out, nil
}

func ParseSymbolResonanceAttempt(body []byte) (SymbolResonanceAttemptRequest, error) {
	var out SymbolResonanceAttemptRequest
	if len(body) != 16 || body[13] != 0 || body[14] != 0 || body[15] != 0 {
		return out, fmt.Errorf("invalid symbol resonance attempt frame")
	}
	out.Opaque = body[0]
	out.CardIndex = binary.LittleEndian.Uint32(body[1:])
	out.InventorySlot = int32(binary.LittleEndian.Uint32(body[5:]))
	out.MaterialItemID = binary.LittleEndian.Uint32(body[9:])
	if out.CardIndex >= 10 || out.InventorySlot < 0 || out.InventorySlot >= 0x8000 ||
		out.MaterialItemID == 0 || out.MaterialItemID > 0x7fffffff {
		return out, fmt.Errorf("invalid symbol resonance attempt fields")
	}
	return out, nil
}

func SymbolResonanceSuccess() []byte {
	b := make([]byte, 16)
	b[0] = 1
	return b
}

func SymbolResonanceFailure(code uint16) []byte {
	b := make([]byte, 16)
	binary.LittleEndian.PutUint16(b[1:], code)
	return b
}

// EncodeSymbolResonanceBoard follows SymbolEmblemResonanceCn115.EncodeBoard.
func EncodeSymbolResonanceBoard(cards []SymbolResonanceCard, result uint32, chain []int) ([]byte, error) {
	if result > 3 || len(chain) > 10 || len(cards) != 0 && len(cards) != 10 {
		return nil, fmt.Errorf("invalid symbol resonance board")
	}
	seen := map[int]bool{}
	for _, idx := range chain {
		if idx < 0 || idx >= 10 || seen[idx] {
			return nil, fmt.Errorf("invalid symbol resonance chain")
		}
		seen[idx] = true
	}
	if len(cards) == 10 {
		for _, c := range cards {
			if c.SymbolType >= 5 || c.Rate > 10000 {
				return nil, fmt.Errorf("invalid symbol resonance card")
			}
		}
	}
	b := make([]byte, SymbolResonanceBoardSize)
	binary.LittleEndian.PutUint32(b[0:], result)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(chain)))
	for i := 0; i < 10; i++ {
		v := int32(-1)
		if i < len(chain) {
			v = int32(chain[i])
		}
		binary.LittleEndian.PutUint32(b[8+i*4:], uint32(v))
	}
	if len(cards) == 10 {
		b[0x30] = 1
		binary.LittleEndian.PutUint32(b[0x34:], 10)
		for i, c := range cards {
			off := 0x38 + i*8
			b[off] = c.SymbolType
			binary.LittleEndian.PutUint32(b[off+4:], c.Rate)
		}
	} else {
		binary.LittleEndian.PutUint32(b[0x34:], 0)
		for i := 0; i < 10; i++ {
			b[0x38+i*8] = 5
		}
	}
	return b, nil
}

func ParseSymbolResonanceActiveCards(board []byte) ([]SymbolResonanceCard, error) {
	if len(board) != SymbolResonanceBoardSize || board[0x30] == 0 ||
		binary.LittleEndian.Uint32(board[0x34:]) != 10 {
		return nil, fmt.Errorf("symbol resonance board is not active")
	}
	cards := make([]SymbolResonanceCard, 10)
	for i := range cards {
		off := 0x38 + i*8
		cards[i] = SymbolResonanceCard{SymbolType: board[off], Rate: binary.LittleEndian.Uint32(board[off+4:])}
		if cards[i].SymbolType >= 5 || cards[i].Rate > 10000 {
			return nil, fmt.Errorf("invalid symbol resonance card entry")
		}
	}
	return cards, nil
}

func SymbolResonanceSnapshot(board []byte) ([]byte, error) {
	if len(board) != SymbolResonanceBoardSize {
		return nil, fmt.Errorf("expected 136-byte symbol resonance board")
	}
	wire := make([]byte, SymbolResonanceWireSize)
	copy(wire, board)
	return wire, nil
}
