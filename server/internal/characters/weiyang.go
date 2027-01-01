package characters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"fmt"
	"time"
)

// ---------------------------------------------------------------------------
// 云上长安 (未央幻境) 物品与制作的持久层。
//
// 两个专属背包空间与 C# WeiyangCn115 一致:
//   space 47 = 辟邪玉/玉荣背包(0..199 未装备,200..208 已装备)
//   space 48 = 司南背包(0..99)
// 所有物品的状态都是 212 字节,放在 item_growth 里(与 C# InventoryItemRecord.State 对齐)。
// ---------------------------------------------------------------------------

const (
	WeiyangOddSpace     byte = 47
	WeiyangCompassSpace byte = 48
)

// WeiyangAddr 定位辟邪玉/司南背包里的一格。
type WeiyangAddr struct {
	Space byte
	Slot  int16
}

// WeiyangItem 是一条带 212 字节状态的辟邪玉/司南物品。
type WeiyangItem struct {
	ID         int64
	Space      byte
	Slot       int16
	Template   uint32
	Durability uint16
	Quantity   uint32
	State      []byte
}

// WeiyangItemsIn 读取某个专属背包空间里的全部物品(按格位升序)。
func (s *Store) WeiyangItemsIn(ctx context.Context, role int64, space byte) ([]WeiyangItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.id,i.space,i.slot,i.template,i.durability,g.state
		FROM items i LEFT JOIN item_growth g ON g.item_id=i.id AND g.character_id=i.character_id
		WHERE i.character_id=? AND i.space=? ORDER BY i.slot`, role, int(space))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WeiyangItem
	for rows.Next() {
		var it WeiyangItem
		var state []byte
		if err = rows.Scan(&it.ID, &it.Space, &it.Slot, &it.Template, &it.Durability, &state); err != nil {
			return nil, err
		}
		if len(state) == 212 {
			it.State = append([]byte(nil), state...)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// WeiyangItemAt 读取某格物品(不存在时 ok=false)。
func (s *Store) WeiyangItemAt(ctx context.Context, role int64, space byte, slot int16) (WeiyangItem, bool, error) {
	var it WeiyangItem
	var state []byte
	err := s.db.QueryRowContext(ctx, `SELECT i.id,i.space,i.slot,i.template,i.durability,g.state
		FROM items i LEFT JOIN item_growth g ON g.item_id=i.id AND g.character_id=i.character_id
		WHERE i.character_id=? AND i.space=? AND i.slot=?`, role, int(space), int(slot)).
		Scan(&it.ID, &it.Space, &it.Slot, &it.Template, &it.Durability, &state)
	if err == sql.ErrNoRows {
		return WeiyangItem{}, false, nil
	}
	if err != nil {
		return WeiyangItem{}, false, err
	}
	if len(state) == 212 {
		it.State = append([]byte(nil), state...)
	}
	return it, true, nil
}

// WeiyangWrite 是一条物品写入: State 为 nil 时删除该格;否则写回 212 字节状态。
type WeiyangWrite struct {
	Space      byte
	Slot       int16
	Template   uint32
	Durability uint16
	State      []byte
}

// WeiyangDebit 从主背包(space 0)扣一组堆叠材料。
type WeiyangDebit struct {
	Space    byte
	Slot     int16
	Template uint32
	Count    uint32
}

// WeiyangCommit 描述一次制作请求的原子提交。
type WeiyangCommit struct {
	Op       uint16
	Sequence uint16
	// Identity 是去掉前缀后的规范请求体,用于识别"同一序列号换了请求"。
	Identity []byte
	Response []byte
	Writes   []WeiyangWrite
	Debits   []WeiyangDebit
	GoldCost uint32
}

// WeiyangCommitResult 是提交结果。
type WeiyangCommitResult struct {
	Response []byte
	Replayed bool
	Gold     uint32
}

// WeiyangGrantItem 在辟邪玉/司南背包里放入一件物品(供掉落、GM 与测试使用)。
func (s *Store) WeiyangGrantItem(ctx context.Context, role int64, space byte, slot int16, template uint32, durability uint16, state []byte) (WeiyangItem, error) {
	out := WeiyangItem{Space: space, Slot: slot, Template: template, Durability: durability}
	if space != WeiyangOddSpace && space != WeiyangCompassSpace {
		return out, fmt.Errorf("invalid weiyang bag space %d", space)
	}
	if template == 0 || len(state) != 212 {
		return out, fmt.Errorf("weiyang item requires a 212-byte state")
	}
	if leUint32(state[2:6]) != template {
		return out, fmt.Errorf("weiyang state template mismatch")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var existing int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM items WHERE character_id=? AND space=? AND slot=?`, role, int(space), int(slot)).Scan(&existing)
	if err == nil {
		return out, fmt.Errorf("weiyang slot %d/%d is occupied", space, slot)
	}
	if err != sql.ErrNoRows {
		return out, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO items(character_id,space,slot,template,durability,origin) VALUES(?,?,?,?,?,?)`,
		role, int(space), int(slot), template, durability, fmt.Sprintf("weiyang-grant:%d:%d:%d:%d", role, space, slot, time.Now().UnixNano()))
	if err != nil {
		return out, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?)
		ON CONFLICT(item_id) DO UPDATE SET state=excluded.state, updated_at=excluded.updated_at`,
		id, role, append([]byte(nil), state...), time.Now().UTC().Format(time.RFC3339)); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	out.ID = id
	out.State = append([]byte(nil), state...)
	return out, nil
}

// WeiyangCommitCraft 在一个事务里完成一次辟邪玉/司南制作:
// 幂等重放判定 → 材料扣除 → 金币扣除 → 物品改写/删除 → 写入回执。
func (s *Store) WeiyangCommitCraft(ctx context.Context, role int64, c WeiyangCommit) (WeiyangCommitResult, error) {
	var out WeiyangCommitResult
	if role <= 0 || c.Op == 0 || len(c.Response) == 0 {
		return out, fmt.Errorf("invalid weiyang commit")
	}
	key := fmt.Sprintf("weiyang:%d:%d", c.Op, c.Sequence)
	sum := sha256.Sum256(c.Identity)
	hash := sum[:]
	now := time.Now().UTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()

	// 1) 重放:同一 operation key 同一请求体直接返回已存应答,不同请求体则拒绝。
	var storedHash, storedResponse []byte
	err = tx.QueryRowContext(ctx, `SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?`, role, key).
		Scan(&storedHash, &storedResponse)
	if err == nil {
		if !bytes.Equal(storedHash, hash) {
			return out, fmt.Errorf("weiyang craft sequence already describes another request")
		}
		gold, gerr := walletGoldTx(ctx, tx, role)
		if gerr != nil {
			return out, gerr
		}
		out.Response = append([]byte(nil), storedResponse...)
		out.Replayed = true
		out.Gold = gold
		return out, tx.Commit()
	}
	if err != sql.ErrNoRows {
		return out, err
	}

	// 2) 扣除堆叠材料。
	for _, d := range c.Debits {
		if d.Count == 0 {
			continue
		}
		if d.Slot < 0 {
			return out, fmt.Errorf("invalid weiyang material slot")
		}
		if d.Space != 0 {
			// 辟邪玉/司南背包里的整件消耗(司南融合的虚玉)。
			if d.Count != 1 {
				return out, fmt.Errorf("weiyang bag consumption must be one item")
			}
			var template uint32
			err = tx.QueryRowContext(ctx, `SELECT template FROM items WHERE character_id=? AND space=? AND slot=?`,
				role, int(d.Space), int(d.Slot)).Scan(&template)
			if err == sql.ErrNoRows {
				return out, fmt.Errorf("weiyang material is absent")
			}
			if err != nil {
				return out, err
			}
			if d.Template != 0 && template != d.Template {
				return out, fmt.Errorf("weiyang material identity changed")
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM item_random_options WHERE item_id IN (SELECT id FROM items WHERE character_id=? AND space=? AND slot=?)`,
				role, int(d.Space), int(d.Slot)); err != nil {
				return out, err
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM item_growth WHERE character_id=? AND item_id IN (SELECT id FROM items WHERE character_id=? AND space=? AND slot=?)`,
				role, role, int(d.Space), int(d.Slot)); err != nil {
				return out, err
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM items WHERE character_id=? AND space=? AND slot=?`,
				role, int(d.Space), int(d.Slot)); err != nil {
				return out, err
			}
			continue
		}
		var quantity uint32
		var template uint32
		err = tx.QueryRowContext(ctx, `SELECT template,quantity FROM stackable_items WHERE character_id=? AND slot=?`, role, int(d.Slot)).Scan(&template, &quantity)
		if err == sql.ErrNoRows {
			return out, fmt.Errorf("weiyang material is absent")
		}
		if err != nil {
			return out, err
		}
		if d.Template != 0 && template != d.Template {
			return out, fmt.Errorf("weiyang material identity changed")
		}
		if quantity < d.Count {
			return out, fmt.Errorf("weiyang material is insufficient")
		}
		if quantity == d.Count {
			if _, err = tx.ExecContext(ctx, `DELETE FROM stackable_items WHERE character_id=? AND slot=?`, role, int(d.Slot)); err != nil {
				return out, err
			}
		} else {
			if _, err = tx.ExecContext(ctx, `UPDATE stackable_items SET quantity=quantity-? WHERE character_id=? AND slot=?`, d.Count, role, int(d.Slot)); err != nil {
				return out, err
			}
		}
	}

	// 3) 扣除金币(可用余额不足即失败)。
	if c.GoldCost > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE wallets SET gold=gold-? WHERE character_id=? AND gold>=?`, c.GoldCost, role, c.GoldCost)
		if err != nil {
			return out, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return out, fmt.Errorf("weiyang gold is insufficient")
		}
	}

	// 4) 物品写入/删除。
	for i, w := range c.Writes {
		if w.State == nil {
			if _, err = tx.ExecContext(ctx, `DELETE FROM item_random_options WHERE item_id IN (SELECT id FROM items WHERE character_id=? AND space=? AND slot=?)`,
				role, int(w.Space), int(w.Slot)); err != nil {
				return out, err
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM item_growth WHERE character_id=? AND item_id IN (SELECT id FROM items WHERE character_id=? AND space=? AND slot=?)`,
				role, role, int(w.Space), int(w.Slot)); err != nil {
				return out, err
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM items WHERE character_id=? AND space=? AND slot=?`, role, int(w.Space), int(w.Slot)); err != nil {
				return out, err
			}
			continue
		}
		if len(w.State) != 212 || w.Template == 0 {
			return out, fmt.Errorf("invalid weiyang item state")
		}
		if leUint32(w.State[2:6]) != w.Template {
			return out, fmt.Errorf("weiyang state template mismatch")
		}
		var id int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM items WHERE character_id=? AND space=? AND slot=?`, role, int(w.Space), int(w.Slot)).Scan(&id)
		if err == sql.ErrNoRows {
			res, ierr := tx.ExecContext(ctx, `INSERT INTO items(character_id,space,slot,template,durability,origin) VALUES(?,?,?,?,?,?)`,
				role, int(w.Space), int(w.Slot), w.Template, w.Durability,
				fmt.Sprintf("weiyang:%d:%d:%d:%d:%d", role, w.Space, w.Slot, now.UnixNano(), i))
			if ierr != nil {
				return out, ierr
			}
			if id, ierr = res.LastInsertId(); ierr != nil {
				return out, ierr
			}
		} else if err == nil {
			if _, err = tx.ExecContext(ctx, `UPDATE items SET template=?,durability=? WHERE id=?`, w.Template, w.Durability, id); err != nil {
				return out, err
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM item_random_options WHERE item_id=?`, id); err != nil {
				return out, err
			}
		} else {
			return out, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?)
			ON CONFLICT(item_id) DO UPDATE SET state=excluded.state, updated_at=excluded.updated_at`,
			id, role, append([]byte(nil), w.State...), now.Format(time.RFC3339)); err != nil {
			return out, err
		}
	}

	// 5) 回执。
	if _, err = tx.ExecContext(ctx, `INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at) VALUES(?,?,?,?,?)`,
		role, key, hash, append([]byte(nil), c.Response...), now.Format(time.RFC3339)); err != nil {
		return out, err
	}
	gold, err := walletGoldTx(ctx, tx, role)
	if err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	out.Response = append([]byte(nil), c.Response...)
	out.Gold = gold
	return out, nil
}

func walletGoldTx(ctx context.Context, tx *sql.Tx, role int64) (uint32, error) {
	var gold uint32
	err := tx.QueryRowContext(ctx, `SELECT gold FROM wallets WHERE character_id=?`, role).Scan(&gold)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return gold, err
}

// WeiyangStateTemplate 读取 212 字节状态里的物品号。
func WeiyangStateTemplate(state []byte) uint32 {
	if len(state) != 212 {
		return 0
	}
	return binary.LittleEndian.Uint32(state[2:6])
}
