package characters

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
)

// DiscardRequest 是当前客户端 CMD18(ENUM_CMDPACKET_DELETE_ITEM,"丢弃")的请求。
//
// 取证(三份实测捕获,见 docs/BUG清单.md DNF-063):正文一律 32 字节,排布是
// `u32 长度` + 一段 protobuf 风格消息 + 零填充:
//
//	u32  长度            = 其后有效字节数(实测 0x0F = 6+9、0x11 = 6+11)
//	field 2 (varint)     = 空间/列表类型,0 = 主背包
//	field 3 (length 段)  = { field 1 = 1, field 2 = 格号, field 3 = 模板号, field 4 = 数量 }
//	field 4 (varint)     = 0
//
// 三份样本与实际背包对得上:`10 44 18 d2 08`(格 68、模板 1106)、
// `10 5c 18 c0 ed fb 04`(格 92、模板 10417856)。
type DiscardRequest struct {
	Reason   byte // 1 手动丢弃，2 普通技能材料，3/5 晶体契约技能材料
	Space    byte
	Slot     uint16
	Template uint32
	Count    uint32
	// Body 是长度前缀之后的那一段正文(已校验:长度自洽、尾部全零、字段在实测排布内)。
	// 应答要按同一段形状回显,见 gamewire.DiscardAck 的取证注释。
	Body []byte
}

// DecodeDiscardRequest is intentionally restricted to explicit discards.
// Skill use shares C18 and must never fall through to equipment removal.
func DecodeDiscardRequest(b []byte) (DiscardRequest, error) {
	r, err := DecodeItemRemoval(b)
	if err == nil && r.Reason != 1 {
		return DiscardRequest{}, fmt.Errorf("not a manual discard")
	}
	return r, err
}

// DecodeItemRemoval reads one entry in the CN C18 envelope. The observed
// combat frames have a 01 just outside the length prefix, followed by zeros.
// Do not relax padding checks for manual discards or accept partial batches.
func DecodeItemRemoval(b []byte) (DiscardRequest, error) {
	var r DiscardRequest
	if len(b) != 32 || binary.LittleEndian.Uint32(b) > 28 {
		return r, fmt.Errorf("invalid item removal extent")
	}
	end := 4 + int(binary.LittleEndian.Uint32(b))
	body := b[4:end]
	tail := b[end:]
	read := func(p *[]byte) (uint32, bool) {
		v, n := binary.Uvarint(*p)
		if n <= 0 || v > 0x7fffffff {
			return 0, false
		}
		*p = (*p)[n:]
		return uint32(v), true
	}
	var fields byte
	for len(body) != 0 {
		tag := body[0]
		body = body[1:]
		v, ok := read(&body)
		if !ok {
			return r, fmt.Errorf("invalid item removal field")
		}
		switch {
		case tag == 16 && fields&1 == 0 && v <= 255:
			r.Space = byte(v)
			fields |= 1
		case tag == 26 && fields&2 == 0 && int(v) <= len(body):
			entry := body[:v]
			body = body[v:]
			var values [4]uint32
			var seen byte
			for len(entry) > 0 {
				key := entry[0]
				entry = entry[1:]
				value, ok := read(&entry)
				if !ok || key < 8 || key > 32 || key%8 != 0 {
					return r, fmt.Errorf("invalid item removal entry")
				}
				index := key/8 - 1
				if seen&(1<<index) != 0 {
					return r, fmt.Errorf("duplicate item removal field")
				}
				seen |= 1 << index
				values[index] = value
			}
			if seen != 15 || (values[0] != 1 && values[0] != 2 && values[0] != 3 && values[0] != 5) || values[1] > 32767 || values[2] == 0 || values[3] == 0 {
				return r, fmt.Errorf("unsupported item removal entry")
			}
			r.Reason, r.Slot, r.Template, r.Count = byte(values[0]), uint16(values[1]), values[2], values[3]
			fields |= 2
		case tag == 32 && fields&4 == 0 && v == 0:
			fields |= 4
		default:
			return r, fmt.Errorf("unsupported item removal envelope")
		}
	}
	if fields != 7 {
		return r, fmt.Errorf("incomplete item removal")
	}
	if r.Reason == 2 && len(tail) > 0 && tail[0] == 1 {
		tail = tail[1:]
	}
	for _, v := range tail {
		if v != 0 {
			return r, fmt.Errorf("invalid item removal padding")
		}
	}
	r.Body = append([]byte(nil), b[4:end]...)
	return r, nil
}

// Discard 按请求丢掉格子里的物品:装备整格删、可堆叠按数量扣减,模板号与存档不符一律拒绝。
// 与其它扣减一样在一个事务里做,任何一步失败都整次回滚。
func (s *Store) Discard(ctx context.Context, role int64, r DiscardRequest) (Item, error) {
	out := Item{Slot: r.Slot, Template: r.Template}
	if r.Count == 0 || (r.Reason != 0 && r.Reason != 1) {
		return out, fmt.Errorf("invalid discard reason or count")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	var quantity uint32
	e = tx.QueryRowContext(ctx, "SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=?", role, r.Slot, r.Template).Scan(&quantity)
	switch {
	case e == nil:
		if quantity < r.Count {
			return out, fmt.Errorf("discard wants %d but the slot holds %d", r.Count, quantity)
		}
		out.Quantity = quantity - r.Count
		if out.Quantity == 0 {
			_, e = tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=?", role, r.Slot, r.Template)
		} else {
			_, e = tx.ExecContext(ctx, "UPDATE stackable_items SET quantity=? WHERE character_id=? AND slot=? AND template=?", out.Quantity, role, r.Slot, r.Template)
		}
	case e == sql.ErrNoRows:
		// 装备只许整件丢,数量必须是 1(与出售同一口径)。
		if r.Count != 1 {
			return out, fmt.Errorf("discard of an equipment row must ask for exactly one")
		}
		var id int64
		if e = tx.QueryRowContext(ctx, "SELECT id FROM items WHERE character_id=? AND space=? AND slot=? AND template=?", role, r.Space, r.Slot, r.Template).Scan(&id); e != nil {
			return out, e
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM items WHERE id=? AND character_id=?", id, role); e != nil {
			return out, e
		}
		out.Quantity = 0
	default:
		return out, e
	}
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
