package characters

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"
)

func TestBuffSwapStoreRoundTripAndReplay(t *testing.T) {
	ctx := context.Background()
	s, role := adventureStore(t)
	if err := s.openBuffSwap(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO learned_skills(character_id,tree,skill,level,spent,source) VALUES(?,0,306,1,0,'test')`, role); err != nil {
		t.Fatal(err)
	}
	item, err := s.Collect(ctx, role, "buff-swap:test-coat", 100051414, 60)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	req := []byte{0x32, 0x01, 0x32, 0x32, 0xff, 0xff}
	hash := sha256.Sum256(req)
	resp := []byte{1, 0, 0, 0, 0, 0, 0, 0}
	replayed, stored, err := s.SaveBuffSwap(ctx, role, 306, 50, nil, "op-skill", hash[:], resp, now)
	if err != nil || replayed || len(stored) != 8 || stored[0] != 1 {
		t.Fatalf("save skill = replayed %v stored %x err %v", replayed, stored, err)
	}
	if _, _, err = s.SaveBuffSwap(ctx, role, 9999, 50, nil, "op-unlearned", hash[:], resp, now); err == nil {
		t.Fatal("unlearned skill accepted")
	}
	// 绑定装备到 target 14(上衣栏)。
	replayed, _, err = s.SaveBuffSwap(ctx, role, 306, 14, &item, "op-coat", hash[:], resp, now)
	if err != nil || replayed {
		t.Fatalf("save coat = replayed %v err %v", replayed, err)
	}
	// 同一实例再绑另一个栏位触发 UNIQUE 冲突。
	if _, _, err = s.SaveBuffSwap(ctx, role, 306, 15, &item, "op-dup", hash[:], resp, now); err == nil {
		t.Fatal("same item bound to two targets")
	}
	skill, regs, err := s.ReadBuffSwap(ctx, role)
	if err != nil || skill != 306 || len(regs) != 1 || regs[0].Target != 14 || regs[0].Item.ID != item.ID || regs[0].Item.Template != 100051414 || regs[0].Item.Space != 0 {
		t.Fatalf("read = %d %+v %v", skill, regs, err)
	}
	// 相同操作键 + 相同请求哈希返回已存回执,不重复写入。
	replayed, stored, err = s.SaveBuffSwap(ctx, role, 306, 14, &item, "op-coat", hash[:], resp, now)
	if err != nil || !replayed || len(stored) != 8 {
		t.Fatalf("replay = %v %x %v", replayed, stored, err)
	}
	// 相同操作键 + 不同请求哈希被拒绝。
	other := sha256.Sum256([]byte("other"))
	if _, _, err = s.SaveBuffSwap(ctx, role, 306, 14, &item, "op-coat", other[:], resp, now); err == nil {
		t.Fatal("operation key reused with different request")
	}
	// 清空绑定:target 14 传空来源。
	if _, _, err = s.SaveBuffSwap(ctx, role, 306, 14, nil, "op-clear", hash[:], resp, now); err != nil {
		t.Fatal(err)
	}
	if _, regs, err = s.ReadBuffSwap(ctx, role); err != nil || len(regs) != 0 {
		t.Fatalf("after clear = %+v %v", regs, err)
	}
	// 物品删除后再次读取自动消失。
	if _, _, err = s.SaveBuffSwap(ctx, role, 306, 14, &item, "op-coat-2", hash[:], resp, now); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, `DELETE FROM items WHERE id=?`, item.ID); err != nil {
		t.Fatal(err)
	}
	if _, regs, err = s.ReadBuffSwap(ctx, role); err != nil || len(regs) != 0 {
		t.Fatalf("after item delete = %+v %v", regs, err)
	}
}
