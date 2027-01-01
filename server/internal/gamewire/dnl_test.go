package gamewire

import (
	"encoding/binary"
	"testing"
)

func TestDnlMaterialBagBodyLayout(t *testing.T) {
	body := DnlMaterialBagBody(DnlBagTypeMaterial, DnlMaterialBagFlag, []DnlBagSlot{
		{ItemID: 10332537, Slot: 0, Count: 2},
		{ItemID: 10332548, Slot: 1, Count: 10},
	})
	// 13 + 2*17 = 47 -> 补到 48。
	if len(body) != 48 {
		t.Fatalf("len=%d want 48", len(body))
	}
	if binary.LittleEndian.Uint32(body[0:4]) != 1 || binary.LittleEndian.Uint32(body[4:8]) != 1 {
		t.Fatalf("tag/bagType header wrong: %x", body[:8])
	}
	if body[8] != DnlMaterialBagFlag {
		t.Fatalf("flag=%d want %d", body[8], DnlMaterialBagFlag)
	}
	if got := binary.LittleEndian.Uint32(body[9:13]); got != 2 {
		t.Fatalf("count=%d want 2", got)
	}
	if got := binary.LittleEndian.Uint32(body[13:17]); got != 10332537 {
		t.Fatalf("slot0 item=%d", got)
	}
	if body[17] != 0 {
		t.Fatalf("slot0 index=%d", body[17])
	}
	if got := binary.LittleEndian.Uint32(body[18:22]); got != 2 {
		t.Fatalf("slot0 count=%d", got)
	}
	if got := binary.LittleEndian.Uint32(body[30:34]); got != 10332548 {
		t.Fatalf("slot1 item=%d", got)
	}
	if body[34] != 1 {
		t.Fatalf("slot1 index=%d", body[34])
	}
}

func TestDnlNpcListBodyLayout(t *testing.T) {
	body, err := DnlNpcListBody([]DnlNpcRow{
		{NpcID: DnlNpcFaynID, ShopFlag: 5, SecretShopID: 100000660, GiftExhausted: true, Favor: 250},
		{NpcID: 400001302, Favor: 42, Wearing: 3, Unlocked: []byte{1, 3}, Progress: 59},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 1 + (24+0) + (24+2) = 51
	if len(body) != 51 {
		t.Fatalf("len=%d want 51", len(body))
	}
	if body[0] != 2 {
		t.Fatalf("count=%d want 2", body[0])
	}
	// 法茵:无 unlocked,记录长 24。
	if got := binary.LittleEndian.Uint32(body[1:5]); got != DnlNpcFaynID {
		t.Fatalf("first npc=%d want fayn", got)
	}
	if body[1+4] != 1 {
		t.Fatalf("gift exhausted flag=%d", body[1+4])
	}
	if got := binary.LittleEndian.Uint16(body[1+5 : 1+7]); got != 200 {
		t.Fatalf("favor clamp=%d want 200", got)
	}
	if body[1+16] != 5 {
		t.Fatalf("shop flag=%d want 5", body[1+16])
	}
	if got := binary.LittleEndian.Uint32(body[1+17 : 1+21]); got != 100000660 {
		t.Fatalf("secret shop=%d", got)
	}
	// 阿伊:off=25。
	off := 25
	if got := binary.LittleEndian.Uint32(body[off : off+4]); got != 400001302 {
		t.Fatalf("second npc=%d", got)
	}
	if got := binary.LittleEndian.Uint16(body[off+5 : off+7]); got != 42 {
		t.Fatalf("favor=%d", got)
	}
	if body[off+21] != 3 || body[off+22] != 2 || body[off+23] != 1 || body[off+24] != 3 {
		t.Fatalf("wardrobe bytes=%v", body[off+21:off+27])
	}
	if body[off+25] != 59 {
		t.Fatalf("progress=%d want 59", body[off+25])
	}
}

func TestDnlDailyMissionAndVisitorBodies(t *testing.T) {
	body := DnlDailyMissionBody([3]uint32{20, 27, 31}, [3]int{0, 255, 1})
	if len(body) != 16 || body[0] != 1 {
		t.Fatalf("daily mission len=%d flag=%d", len(body), body[0])
	}
	want := []byte{20, 0, 27, 255, 31, 1}
	for i, v := range want {
		if body[1+i] != v {
			t.Fatalf("mission byte[%d]=%d want %d", 1+i, body[1+i], v)
		}
	}
	vis := DnlDailyVisitorBody(400001318, 15453)
	if len(vis) != 8 || binary.LittleEndian.Uint32(vis[0:4]) != 400001318 || binary.LittleEndian.Uint32(vis[4:8]) != 15453 {
		t.Fatalf("visitor body=%x", vis)
	}
	if got := DnlSealBalanceBody(171285); len(got) != 8 || binary.LittleEndian.Uint32(got) != 171285 || binary.LittleEndian.Uint32(got[4:]) != 0 {
		t.Fatalf("seal body=%x", got)
	}
}

func TestDnlFarmAndRecipeBodies(t *testing.T) {
	plots := DnlFarmPlotsBody([]DnlFarmPlot{{PlotID: 0, SeedItemID: 10332600, MatureUnix: 1800000000, Boosted: true}})
	// 1 + 13 = 14 -> 至少 16 字节并补到 4 的倍数。
	if len(plots) != 16 || plots[0] != 1 {
		t.Fatalf("farm len=%d count=%d", len(plots), plots[0])
	}
	if binary.LittleEndian.Uint32(plots[5:9]) != 10332600 || plots[13] != 1 {
		t.Fatalf("farm plot record wrong: %x", plots[:14])
	}
	recipes := DnlLearnedRecipesBody([]uint32{1001, 1002})
	if len(recipes) != 9+2*17 {
		t.Fatalf("recipe len=%d", len(recipes))
	}
	if binary.LittleEndian.Uint32(recipes[0:4]) != 2 || binary.LittleEndian.Uint32(recipes[5:9]) != 2 {
		t.Fatalf("recipe header wrong: %x", recipes[:9])
	}
	if binary.LittleEndian.Uint32(recipes[14:18]) != 1 {
		t.Fatalf("recipe v1=%d", binary.LittleEndian.Uint32(recipes[14:18]))
	}
}
