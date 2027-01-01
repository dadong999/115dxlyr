package gamewire

import (
	"encoding/binary"
	"fmt"
	"sort"
)

// 56.7.15 冒险团(Explorer Club)协议。字段布局对照 C# 参考实现
// DNF115CN.Protocol.Game.ExplorerClubCn115 / ExplorerCollectionCn115。

const (
	ExplorerQueryOpcode    = 1395
	ExplorerStateNotify    = 1331
	ExplorerPurchaseOpcode = 1406
	ExplorerBookOpcode     = 2139
	ExplorerBookNotify     = 2425
	ExplorerCandidates     = 1468
	ExplorerRegister       = 1469
	ExplorerRemove         = 1470
	ExplorerShopBlobLength = 8304
	ExplorerRosterLength   = 5500
)

type ExplorerQuery struct {
	Character uint16
	Mode      uint32
}

type ExplorerClass struct {
	Job       byte
	Growth    byte
	Awakening byte
}

type ExplorerCharacterRegistration struct {
	Server    byte
	Character uint32
	Class     ExplorerClass
}

type ExplorerBookRegistration struct {
	Operation uint32
	Book      uint32
	Space     byte
	Slot      uint32
}

type ExplorerPurchase struct {
	Shop     byte
	Item     uint32
	Quantity uint32
}

// DecodeExplorerQuery 解析 CMD1395 查询体。56.7.15 的布局为
// u16 角色号 + u32 模式(mode 0/1=概览,2=名单),其余为零;长度 6 或 16。
// 旧版 55.9 的 u16 角色 + u8 mode=2 也落在同一形状里。
func DecodeExplorerQuery(b []byte) (ExplorerQuery, error) {
	var q ExplorerQuery
	if len(b) != 6 && len(b) != 16 {
		return q, fmt.Errorf("unsupported explorer query length %d", len(b))
	}
	for _, v := range b[6:] {
		if v != 0 {
			return q, fmt.Errorf("unknown explorer query padding")
		}
	}
	q.Character = binary.LittleEndian.Uint16(b[0:2])
	q.Mode = binary.LittleEndian.Uint32(b[2:6])
	if q.Character == 0 || q.Mode > 2 {
		return q, fmt.Errorf("invalid explorer query character=%d mode=%d", q.Character, q.Mode)
	}
	return q, nil
}

func ExplorerIdentity(q ExplorerQuery, server byte, channel uint32) []byte {
	body := make([]byte, 0, 12)
	body = append(body, 1)
	body = binary.LittleEndian.AppendUint32(body, q.Mode)
	body = append(body, server)
	body = binary.LittleEndian.AppendUint32(body, channel)
	body = binary.LittleEndian.AppendUint16(body, q.Character)
	return body
}

// ExplorerOverview 组装 mode 0/1 的冒险团概览应答(语义 8304 字节 blob,
// 总长随团名长度变化)。wallets 键为商店号 0..4,值为 (积分, 余数);
// purchases 为 item→本期已购数量。
func ExplorerOverview(q ExplorerQuery, server byte, channel uint32, createdDate uint32, name []byte, level uint32, experience uint64, characters uint16, wallets map[byte][2]uint32, purchases map[uint32]uint32) ([]byte, error) {
	if q.Mode > 1 || level == 0 || len(name) > 16 || len(purchases) > 1024 {
		return nil, fmt.Errorf("invalid explorer overview state")
	}
	for shop := range wallets {
		if shop > 4 {
			return nil, fmt.Errorf("invalid explorer wallet shop %d", shop)
		}
	}
	state := make([]byte, ExplorerShopBlobLength)
	binary.LittleEndian.PutUint32(state[0:4], level)
	binary.LittleEndian.PutUint64(state[8:16], experience)
	binary.LittleEndian.PutUint16(state[68:70], characters)
	for shop, wallet := range wallets {
		off := 72 + 8*int(shop)
		binary.LittleEndian.PutUint32(state[off:off+4], wallet[0])
		binary.LittleEndian.PutUint32(state[off+4:off+8], wallet[1])
	}
	items := make([]uint32, 0, len(purchases))
	for item := range purchases {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i] < items[j] })
	off := 112
	for _, item := range items {
		binary.LittleEndian.PutUint32(state[off:off+4], item)
		binary.LittleEndian.PutUint32(state[off+4:off+8], purchases[item])
		off += 8
	}
	body := ExplorerIdentity(q, server, channel)
	body = binary.LittleEndian.AppendUint32(body, createdDate)
	body = binary.LittleEndian.AppendUint32(body, 0)
	body = binary.LittleEndian.AppendUint32(body, uint32(len(state)))
	body = append(body, state...)
	body = binary.LittleEndian.AppendUint32(body, uint32(len(name)))
	body = append(body, name...)
	body = binary.LittleEndian.AppendUint16(body, 0)
	body = binary.LittleEndian.AppendUint32(body, 0)
	body = binary.LittleEndian.AppendUint16(body, 0)
	body = append(body, 0)
	body = binary.LittleEndian.AppendUint32(body, 0)
	body = binary.LittleEndian.AppendUint32(body, 0)
	return body, nil
}

// ExplorerRoster 是 mode 2 的 5500 字节角色收藏名单应答。
func ExplorerRoster(q ExplorerQuery, server byte, channel uint32, roster []byte) ([]byte, error) {
	if q.Mode != 2 || len(roster) != ExplorerRosterLength {
		return nil, fmt.Errorf("invalid explorer roster")
	}
	body := ExplorerIdentity(q, server, channel)
	body = binary.LittleEndian.AppendUint32(body, uint32(len(roster)))
	body = append(body, roster...)
	body = binary.LittleEndian.AppendUint32(body, 0)
	body = binary.LittleEndian.AppendUint32(body, 0)
	body = binary.LittleEndian.AppendUint32(body, 0)
	body = binary.LittleEndian.AppendUint16(body, 0)
	body = binary.LittleEndian.AppendUint32(body, 0)
	return body, nil
}

// ExplorerCharacterRow 组装 52 字节角色行。candidate=true 时 +8 存等级、
// 名字从 +20 开始且最多 22 字节(候选列表),否则 +8 存角色号、名字从 +12 开始。
func ExplorerCharacterRow(job, growth byte, key, id uint32, name []byte, server, awakening, level byte, candidate bool) ([]byte, error) {
	if len(name) > 29 {
		return nil, fmt.Errorf("explorer character name too long")
	}
	row := make([]byte, 52)
	row[0], row[1] = job, growth
	binary.LittleEndian.PutUint32(row[4:8], key)
	if candidate {
		binary.LittleEndian.PutUint32(row[8:12], uint32(level))
	} else {
		binary.LittleEndian.PutUint32(row[8:12], id)
	}
	off := 12
	if candidate {
		off = 20
	}
	max := 42 - off
	n := len(name)
	if n > max {
		n = max
	}
	copy(row[off:], name[:n])
	row[42] = server
	binary.LittleEndian.PutUint16(row[44:46], uint16(awakening))
	binary.LittleEndian.PutUint32(row[48:52], uint32(level))
	return row, nil
}

func ExplorerCandidatesReply(server byte, rows [][]byte) ([]byte, error) {
	if len(rows) > 255 {
		return nil, fmt.Errorf("too many explorer candidates")
	}
	body := []byte{1, 1, server, byte(len(rows))}
	for _, row := range rows {
		if len(row) != 52 {
			return nil, fmt.Errorf("invalid explorer candidate row")
		}
		body = append(body, row...)
	}
	return body, nil
}

func ExplorerCharacterReply(row []byte) ([]byte, error) {
	if len(row) != 52 {
		return nil, fmt.Errorf("invalid explorer character row")
	}
	body := []byte{1}
	body = binary.LittleEndian.AppendUint32(body, 52)
	return append(body, row...), nil
}

// ExplorerBookReply 是 CMD2139 应答:成功 1 字节;失败为 0 + u16 错误码,
// 随后都带 u32 operation、u32 book、u32 canonical item。
func ExplorerBookReply(success bool, operation, book, item uint32, errCode uint16) []byte {
	var body []byte
	if success {
		body = []byte{1}
	} else {
		body = []byte{0}
		body = binary.LittleEndian.AppendUint16(body, errCode)
	}
	body = binary.LittleEndian.AppendUint32(body, operation)
	body = binary.LittleEndian.AppendUint32(body, book)
	body = binary.LittleEndian.AppendUint32(body, item)
	return body
}

// ExplorerBookState 是 NOTI2425:u32 书号 + 已登记物品列表 + 已完成组列表。
func ExplorerBookState(book uint32, items, groups []uint32) []byte {
	body := binary.LittleEndian.AppendUint32(nil, book)
	body = binary.LittleEndian.AppendUint32(body, uint32(len(items)))
	for _, item := range items {
		body = binary.LittleEndian.AppendUint32(body, item)
	}
	body = binary.LittleEndian.AppendUint32(body, uint32(len(groups)))
	for _, group := range groups {
		body = binary.LittleEndian.AppendUint32(body, group)
	}
	return body
}

func ExplorerPurchaseReply(success bool, errCode uint16) []byte {
	if success {
		return []byte{1}
	}
	return []byte{0, byte(errCode), byte(errCode >> 8)}
}

func DecodeExplorerClass(b []byte) (ExplorerClass, error) {
	var c ExplorerClass
	if len(b) != 2 && len(b) != 8 && len(b) != 16 {
		return c, fmt.Errorf("unsupported explorer class length %d", len(b))
	}
	for _, v := range b[2:] {
		if v != 0 {
			return c, fmt.Errorf("unknown explorer class padding")
		}
	}
	if b[1]&0x80 != 0 {
		return c, fmt.Errorf("invalid explorer class flags")
	}
	c.Job = b[0]
	c.Growth = b[1] & 0x0f
	c.Awakening = (b[1] >> 4) & 0x07
	return c, nil
}

func DecodeExplorerCharacterRegistration(b []byte) (ExplorerCharacterRegistration, error) {
	var r ExplorerCharacterRegistration
	if len(b) != 7 && len(b) != 8 {
		return r, fmt.Errorf("unsupported explorer character registration length %d", len(b))
	}
	for _, v := range b[7:] {
		if v != 0 {
			return r, fmt.Errorf("unknown explorer character registration padding")
		}
	}
	if b[6]&0x80 != 0 {
		return r, fmt.Errorf("invalid explorer character registration flags")
	}
	r.Server = b[0]
	r.Character = binary.LittleEndian.Uint32(b[1:5])
	r.Class = ExplorerClass{Job: b[5], Growth: b[6] & 0x0f, Awakening: (b[6] >> 4) & 0x07}
	if r.Character == 0 {
		return r, fmt.Errorf("missing explorer character id")
	}
	return r, nil
}

func DecodeExplorerBookRegistration(b []byte) (ExplorerBookRegistration, error) {
	var r ExplorerBookRegistration
	if len(b) != 14 && len(b) != 16 {
		return r, fmt.Errorf("unsupported explorer book registration length %d", len(b))
	}
	for _, v := range b[14:] {
		if v != 0 {
			return r, fmt.Errorf("unknown explorer book registration padding")
		}
	}
	r.Operation = binary.LittleEndian.Uint32(b[1:5])
	r.Book = binary.LittleEndian.Uint32(b[5:9])
	r.Space = b[9]
	r.Slot = binary.LittleEndian.Uint32(b[10:14])
	if r.Book > 1 || r.Operation != 0 || r.Space != 0 || r.Slot > 32767 {
		return r, fmt.Errorf("unsupported explorer book registration")
	}
	return r, nil
}

func DecodeExplorerPurchase(b []byte) (ExplorerPurchase, error) {
	var p ExplorerPurchase
	if len(b) != 9 && len(b) != 16 {
		return p, fmt.Errorf("unsupported explorer purchase length %d", len(b))
	}
	for _, v := range b[9:] {
		if v != 0 {
			return p, fmt.Errorf("unknown explorer purchase padding")
		}
	}
	p.Shop = b[0]
	p.Item = binary.LittleEndian.Uint32(b[1:5])
	p.Quantity = binary.LittleEndian.Uint32(b[5:9])
	if p.Shop > 4 || p.Item == 0 || p.Item > 0x7fffffff || p.Quantity == 0 || p.Quantity > 0x7fffffff {
		return p, fmt.Errorf("invalid explorer purchase")
	}
	return p, nil
}
