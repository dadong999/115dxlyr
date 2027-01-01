package characters

import (
	"context"
	"testing"
)

func TestExplorerStateAndWalletSync(t *testing.T) {
	ctx := context.Background()
	s, role := adventureStore(t)
	if _, _, err := s.AddExperience(ctx, role, "explorer-test", 250, func(uint64) byte { return 1 }); err != nil {
		t.Fatal(err)
	}
	rule := ExplorerShopRule{Shop: 0, Maximum: 1000, ExperiencePerPoint: 100, PointsPerStep: 2}
	state, err := s.ExplorerState(ctx, []ExplorerShopRule{rule}, "202701")
	if err != nil {
		t.Fatal(err)
	}
	if state.Experience != 250 || state.Wallets[0] != [2]uint32{4, 50} {
		t.Fatalf("state = %+v", state)
	}
	// 再次读取不重复发放积分(remainder 保留,checkpoint 前移)。
	if _, _, err = s.AddExperience(ctx, role, "explorer-test-2", 60, func(uint64) byte { return 1 }); err != nil {
		t.Fatal(err)
	}
	state, err = s.ExplorerState(ctx, []ExplorerShopRule{rule}, "202701")
	if err != nil {
		t.Fatal(err)
	}
	if state.Wallets[0] != [2]uint32{6, 10} {
		t.Fatalf("wallet after +60 = %+v", state.Wallets[0])
	}
	if state, err = s.ExplorerState(ctx, []ExplorerShopRule{rule}, "202702"); err != nil {
		t.Fatal(err)
	}
	// 未标 reset point 的商店跨月不重置。
	if state.Wallets[0][0] != 6 {
		t.Fatalf("non-reset shop lost points: %+v", state.Wallets[0])
	}
	resetRule := rule
	resetRule.ResetPoints = true
	state, err = s.ExplorerState(ctx, []ExplorerShopRule{resetRule}, "202703")
	if err != nil {
		t.Fatal(err)
	}
	if state.Wallets[0][0] != 0 || state.Wallets[0][1] != 0 {
		t.Fatalf("reset shop kept points: %+v", state.Wallets[0])
	}
}

func TestExplorerBookRegistrationConsumesAndRewards(t *testing.T) {
	ctx := context.Background()
	s, role := adventureStore(t)
	if err := s.OpenMail(ctx); err != nil {
		t.Fatal(err)
	}
	item, err := s.Collect(ctx, role, "explorer-book:test", 100261068, 40)
	if err != nil {
		t.Fatal(err)
	}
	groups := []ExplorerBookGroup{{Id: 0, Items: []uint32{100261068}, Required: 1}}
	reward := MailAttachment{Template: 10348588, Kind: "[waste]", Count: 1, StackLimit: 1}
	status, canonical, err := s.ExplorerRegisterBook(ctx, role, "src", "op-1", 1, uint32(item.Slot), true, 1700000000, groups,
		func(template uint32) (uint32, bool) { return template, template == 100261068 },
		func(groupID uint32) ([]MailAttachment, bool) { return []MailAttachment{reward}, groupID == 0 })
	if err != nil || status != "applied" || canonical != 100261068 {
		t.Fatalf("register = %s %d %v", status, canonical, err)
	}
	items, err := s.Items(ctx, role)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range items {
		if row.Template == 100261068 {
			t.Fatal("registered item was not consumed")
		}
	}
	bookItems, bookGroups, err := s.ExplorerBook(ctx, 1)
	if err != nil || len(bookItems) != 1 || bookItems[0] != 100261068 || len(bookGroups) != 1 || bookGroups[0] != 0 {
		t.Fatalf("book = %v %v %v", bookItems, bookGroups, err)
	}
	if reg, err := s.AdventureRegistered(ctx, role, "src"); err != nil || !reg[100261068] {
		t.Fatalf("legacy adventure_collection mirror missing: %v %v", reg, err)
	}
	// 同一请求重放(operation 相同)按 already 回执,不重复发奖。
	status, canonical, err = s.ExplorerRegisterBook(ctx, role, "src", "op-1", 1, uint32(item.Slot), true, 1700000000, groups,
		func(template uint32) (uint32, bool) { return template, true },
		func(groupID uint32) ([]MailAttachment, bool) { return []MailAttachment{reward}, true })
	if err != nil || status != "already" || canonical != 100261068 {
		t.Fatalf("replay = %s %d %v", status, canonical, err)
	}
	var mails int
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_text_v106 WHERE recipient_id=? AND sender_name='冒险团'`, role).Scan(&mails); err != nil {
		t.Fatal(err)
	}
	if mails != 1 {
		t.Fatalf("reward mails = %d, want 1", mails)
	}
}

// C# Cn115ExplorerClub.Purchase 通过 Cn115StackGrantPlanner.Plan 把商品直接
// 放进角色背包(不走邮件)。Go 曾把商品投递到邮件,断点在于客户端买完看不到
// 背包变化。这条测试锁住"直接入包 + 不产生邮件 + 同 operation 重放幂等"。
func TestExplorerPurchaseDeliversIntoBag(t *testing.T) {
	ctx := context.Background()
	s, role := adventureStore(t)
	if err := s.OpenMail(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddExperience(ctx, role, "explorer-buy-xp", 100000, func(uint64) byte { return 1 }); err != nil {
		t.Fatal(err)
	}
	rule := ExplorerShopRule{Shop: 0, Maximum: 100000, ExperiencePerPoint: 100, PointsPerStep: 2}
	if _, err := s.ExplorerState(ctx, []ExplorerShopRule{rule}, "202701"); err != nil {
		t.Fatal(err)
	}
	stack := MailAttachment{Template: 10348588, Kind: "[waste]", Count: 3, StackLimit: 10}
	deliver := func(qty uint32) (MailAttachment, bool) {
		a := stack
		a.Count = qty
		return a, true
	}
	status, err := s.ExplorerPurchase(ctx, role, "op-bag-1", "202701", 0, 10348588, 3, 100, 10, 100, rule, 1700000000, deliver)
	if err != nil || status != "applied" {
		t.Fatalf("purchase = %s %v", status, err)
	}
	items, err := s.Items(ctx, role)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range items {
		if it.Template == 10348588 {
			found = true
			if it.Quantity != 3 {
				t.Fatalf("bag quantity = %d, want 3", it.Quantity)
			}
		}
	}
	if !found {
		t.Fatal("purchased stackable was not placed in the bag")
	}
	var mails int
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_text_v106 WHERE recipient_id=?`, role).Scan(&mails); err != nil {
		t.Fatal(err)
	}
	if mails != 0 {
		t.Fatalf("explorer purchase produced %d mails, want 0", mails)
	}
	// 同一 operation 重放:幂等回执,不二次入包也不二次扣积分。
	if status, err = s.ExplorerPurchase(ctx, role, "op-bag-1", "202701", 0, 10348588, 3, 100, 10, 100, rule, 1700000000, deliver); err != nil || status != "replayed" {
		t.Fatalf("replay = %s %v", status, err)
	}
}

func TestExplorerRosterRegistration(t *testing.T) {
	ctx := context.Background()
	s, role := adventureStore(t)
	ok, err := s.ExplorerRegisterCharacter(ctx, role, 7, 2)
	if err != nil || !ok {
		t.Fatalf("register = %v %v", ok, err)
	}
	ids, err := s.ExplorerRegisteredCharacters(ctx)
	if err != nil || len(ids) != 1 || ids[0] != role {
		t.Fatalf("registered = %v %v", ids, err)
	}
	if ok, err = s.ExplorerRemoveCharacter(ctx, 7, 2); err != nil || !ok {
		t.Fatalf("remove = %v %v", ok, err)
	}
	if ids, err = s.ExplorerRegisteredCharacters(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("after remove = %v %v", ids, err)
	}
}
