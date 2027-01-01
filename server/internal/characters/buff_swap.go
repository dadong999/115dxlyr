package characters

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"time"
)

// 56.7.15 增益强化(Buff Swap)持久化。表结构与语义对照 C# SqliteBuffSwapStore:
//
//	character_buff_swap(character_id, skill) —— 角色当前登记的增益技能(0=未选)
//	character_buff_item(character_id, target, instance_id) —— 每个装备/装扮/
//	  宠物栏位(target 0..49,50=技能目标)绑定的物品实例;同一实例只能绑一个栏位
//
// 绑定按 items.id 引用,物品移动后仍指向同一实例(快照用其当前 space/slot),
// 物品删除后 join 不到自动从快照消失,与 C# 的 ON DELETE CASCADE 效果一致。
const buffSwapSchema = `CREATE TABLE IF NOT EXISTS character_buff_swap(character_id INTEGER PRIMARY KEY, skill INTEGER NOT NULL CHECK(skill BETWEEN 0 AND 65535));
CREATE TABLE IF NOT EXISTS character_buff_item(character_id INTEGER NOT NULL, target INTEGER NOT NULL CHECK(target BETWEEN 0 AND 49), instance_id INTEGER NOT NULL, PRIMARY KEY(character_id,target), UNIQUE(character_id,instance_id));`

type BuffSwapRegistration struct {
	Target byte
	Item   Item
}

func (s *Store) openBuffSwap(ctx context.Context) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS character_buff_swap(character_id INTEGER PRIMARY KEY, skill INTEGER NOT NULL CHECK(skill BETWEEN 0 AND 65535))`,
		`CREATE TABLE IF NOT EXISTS character_buff_item(character_id INTEGER NOT NULL, target INTEGER NOT NULL CHECK(target BETWEEN 0 AND 49), instance_id INTEGER NOT NULL, PRIMARY KEY(character_id,target), UNIQUE(character_id,instance_id))`,
		`CREATE TABLE IF NOT EXISTS learned_skills(character_id INTEGER NOT NULL,tree INTEGER NOT NULL,skill INTEGER NOT NULL,level INTEGER NOT NULL,spent INTEGER NOT NULL,source TEXT NOT NULL,PRIMARY KEY(character_id,tree,skill))`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

// HasLearnedSkill 对应 C# SqliteBuffSwapStore.HasLearnedSkill:任意技能页里
// level>0 即视为已学习。
func (s *Store) HasLearnedSkill(ctx context.Context, role int64, skill uint16) (bool, error) {
	if skill == 0 {
		return true, nil
	}
	if err := s.openBuffSwap(ctx); err != nil {
		return false, err
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM learned_skills WHERE character_id=? AND skill=? AND level>0`, role, skill).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// ReadBuffSwap 读取角色登记的增益技能与绑定物品(只返回当前仍存在的实例)。
func (s *Store) ReadBuffSwap(ctx context.Context, role int64) (uint16, []BuffSwapRegistration, error) {
	if err := s.openBuffSwap(ctx); err != nil {
		return 0, nil, err
	}
	var skill uint16
	err := s.db.QueryRowContext(ctx, `SELECT b.skill FROM character_buff_swap b JOIN characters c ON c.id=b.character_id WHERE b.character_id=? AND c.account='local-stage1'`, role).Scan(&skill)
	if err == sql.ErrNoRows {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT b.target,i.id,i.space,i.slot,i.template,i.durability,coalesce(g.state,x'')
		FROM character_buff_item b
		JOIN items i ON i.id=b.instance_id AND i.character_id=b.character_id
		LEFT JOIN item_growth g ON g.item_id=i.id AND g.character_id=i.character_id
		WHERE b.character_id=? ORDER BY b.target`, role)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var regs []BuffSwapRegistration
	for rows.Next() {
		var target int
		var item Item
		var state []byte
		if err = rows.Scan(&target, &item.ID, &item.Space, &item.Slot, &item.Template, &item.Durability, &state); err != nil {
			return 0, nil, err
		}
		if len(state) == 212 {
			item.State = append([]byte(nil), state...)
		}
		regs = append(regs, BuffSwapRegistration{Target: byte(target), Item: item})
	}
	return skill, regs, rows.Err()
}

// SaveBuffSwap 在单个事务里保存一次增益强化编辑,行为对照 C# SqliteBuffSwapStore.Save:
//   - operationKey 幂等:同 key 同请求哈希返回已存回执;同 key 不同请求报错
//   - target=50 是技能目标,source 必须为空;否则按 target 覆盖绑定(空来源=解除)
//   - 非空 skill 必须是该角色已学习的技能
//   - source 非空时校验实例仍然存在且模板/格位未变(并发保护)
//   - 同一实例不能绑定到两个目标(UNIQUE 冲突返回错误,由上层回失败回执)
func (s *Store) SaveBuffSwap(ctx context.Context, role int64, skill uint16, target byte, source *Item, operationKey string, requestHash, response []byte, now time.Time) (bool, []byte, error) {
	if target > 50 || (target == 50 && source != nil) || operationKey == "" || len(operationKey) > 128 || len(requestHash) != 32 || len(response) != 8 {
		return false, nil, fmt.Errorf("invalid buff registration transaction")
	}
	if err := s.openBuffSwap(ctx); err != nil {
		return false, nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, nil, err
	}
	defer tx.Rollback()
	var owned int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM characters WHERE id=? AND account='local-stage1'`, role).Scan(&owned); err != nil {
		return false, nil, err
	}
	if owned != 1 {
		return false, nil, fmt.Errorf("buff registration character %d missing", role)
	}
	var storedHash, storedResponse []byte
	err = tx.QueryRowContext(ctx, `SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?`, role, operationKey).Scan(&storedHash, &storedResponse)
	if err == nil {
		if !bytes.Equal(storedHash, requestHash) {
			return false, nil, fmt.Errorf("buff operation key already belongs to a different request")
		}
		if err = tx.Commit(); err != nil {
			return false, nil, err
		}
		return true, append([]byte(nil), storedResponse...), nil
	}
	if err != sql.ErrNoRows {
		return false, nil, err
	}
	if skill != 0 {
		var learned int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM learned_skills WHERE character_id=? AND skill=? AND level>0`, role, skill).Scan(&learned); err != nil {
			return false, nil, err
		}
		if learned == 0 {
			return false, nil, fmt.Errorf("buff skill %d is not learned", skill)
		}
	}
	if source != nil {
		var matched int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM items WHERE id=? AND character_id=? AND template=? AND space=? AND slot=?`,
			source.ID, role, source.Template, source.Space, source.Slot).Scan(&matched); err != nil {
			return false, nil, err
		}
		if matched != 1 {
			return false, nil, fmt.Errorf("buff source item changed concurrently")
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO character_buff_swap(character_id,skill) VALUES(?,?)
		ON CONFLICT(character_id) DO UPDATE SET skill=excluded.skill`, role, skill); err != nil {
		return false, nil, err
	}
	if target != 50 {
		if _, err = tx.ExecContext(ctx, `DELETE FROM character_buff_item WHERE character_id=? AND target=?`, role, target); err != nil {
			return false, nil, err
		}
		if source != nil {
			if _, err = tx.ExecContext(ctx, `INSERT INTO character_buff_item(character_id,target,instance_id) VALUES(?,?,?)`, role, target, source.ID); err != nil {
				return false, nil, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at) VALUES(?,?,?,?,?)`,
		role, operationKey, requestHash, response, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return false, nil, err
	}
	if err = tx.Commit(); err != nil {
		return false, nil, err
	}
	return false, append([]byte(nil), response...), nil
}
