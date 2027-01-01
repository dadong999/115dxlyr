package main

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

func newParadoxEnv(t *testing.T, roleID int64) (compatOpEnv, *[]dnlSentPacket) {
	t.Helper()
	store, err := characters.Open(filepath.Join(t.TempDir(), "paradox.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.OpenGameplay(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, _, _ = store.ExpandGoldCarry(context.Background(), roleID, "paradox-test", 1)
	sent := &[]dnlSentPacket{}
	env := compatOpEnv{
		store: store,
		role:  &characters.Role{ID: roleID},
		raw:   make([]byte, 21),
		plain: make([]byte, 8),
		send: func(kind byte, id uint16, payload []byte) error {
			*sent = append(*sent, dnlSentPacket{kind: kind, id: id, body: append([]byte(nil), payload...)})
			return nil
		},
		event: func(map[string]any) {},
	}
	return env, sent
}

func paradoxPackets(sent []dnlSentPacket, kind byte, id uint16) []dnlSentPacket {
	var out []dnlSentPacket
	for _, p := range sent {
		if p.kind == kind && p.id == id {
			out = append(out, p)
		}
	}
	return out
}

func TestParadoxCatalogMatchesCSharpShape(t *testing.T) {
	// 40 区 × 5 预设,中心格逻辑号 3 → 视觉号 3,类型 MAIN。
	for region := 0; region < catalog.ParadoxRegions; region++ {
		for area := 0; area < catalog.ParadoxAreas; area++ {
			cell, ok := catalog.ParadoxCellAt(region, 0, area, catalog.ParadoxCenter)
			if !ok || cell.Type != "MAIN" || cell.Visual != 3 {
				t.Fatalf("region %d area %d center=%+v ok=%v", region, area, cell, ok)
			}
		}
	}
	if v := catalog.ParadoxVisualToLogical(0, 0, 0, 3); v != 3 {
		t.Fatalf("visual 3 logical=%d want 3", v)
	}
	// 中心按 0→4 顺序推进。
	if !catalog.ParadoxCanEnterCenter(0, 0) {
		t.Fatal("area 0 center must be enterable")
	}
	if catalog.ParadoxCanEnterCenter(1, 0) {
		t.Fatal("area 1 center requires area 0 cleared first")
	}
	cleared := int64(1) << uint(0*catalog.ParadoxCells+catalog.ParadoxCenter)
	if !catalog.ParadoxCanEnterCenter(1, cleared) {
		t.Fatal("area 1 center should open after area 0 cleared")
	}
}

func TestParadoxBoardOpenPushesProjection(t *testing.T) {
	env, sent := newParadoxEnv(t, 9201)
	env.op = 2393
	env.raw = make([]byte, 21)
	env.plain = make([]byte, 8)
	env.plain[0] = 0
	handled, err := paradoxOpsDispatch(env)
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	ack := paradoxPackets(*sent, 1, 2393)
	if len(ack) != 1 || len(ack[0].body) != 6 || ack[0].body[0] != 1 {
		t.Fatalf("2393 ack=%+v", ack)
	}
	board := paradoxPackets(*sent, 0, 2839)
	if len(board) != 1 || len(board[0].body) != 226 {
		t.Fatalf("2839 projection missing or wrong size: %d", len(board))
	}
	body := board[0].body
	if body[0] != 0 || body[1] != 0 {
		t.Fatalf("region/selector mismatch: %x", body[:6])
	}
	// 每区中心格(type code 1 = MAIN)必须标记为 1(可见)。
	for area := 0; area < catalog.ParadoxAreas; area++ {
		num := area*catalog.ParadoxCells + catalog.ParadoxCenter
		off := 6 + num*6
		if got := int32(binary.LittleEndian.Uint32(body[off : off+4])); got != 1 {
			t.Fatalf("area %d center state=%d want 1", area, got)
		}
		if body[off+4] != 1 {
			t.Fatalf("area %d center stage code=%d want MAIN(1)", area, body[off+4])
		}
	}
	if binary.LittleEndian.Uint16(body[216:218]) != catalog.ParadoxMainTickets {
		t.Fatalf("main ticket field mismatch")
	}
	if binary.LittleEndian.Uint16(body[220:222]) != catalog.ParadoxDiscoveryTickets {
		t.Fatalf("discovery ticket field mismatch")
	}
	for _, id := range []uint16{2840, 2842, 2845} {
		if got := paradoxPackets(*sent, 0, id); len(got) != 1 {
			t.Fatalf("notification %d missing", id)
		}
	}
}

func TestParadoxDiscoverSpendsTicketAndRejectsCenter(t *testing.T) {
	env, sent := newParadoxEnv(t, 9202)
	ctx := context.Background()
	env.op = 2395
	env.raw = make([]byte, 21)
	// 8 字节布局: selector=0, area=plain[2], cell=plain[3]。
	env.plain = make([]byte, 8)
	env.plain[2] = 0 // area 0
	env.plain[3] = 2 // cell 2 (与中心 3 相邻)
	handled, err := paradoxOpsDispatch(env)
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	ack := paradoxPackets(*sent, 1, 2395)
	if len(ack) != 1 || len(ack[0].body) != 7 || ack[0].body[0] != 1 || ack[0].body[5] != 0 || ack[0].body[6] != 2 {
		t.Fatalf("2395 accept ack=%+v", ack)
	}
	st, err := env.store.ParadoxState(ctx, 9202, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if st.DiscoveryTickets != catalog.ParadoxDiscoveryTickets-1 {
		t.Fatalf("discovery tickets=%d want %d", st.DiscoveryTickets, catalog.ParadoxDiscoveryTickets-1)
	}
	if st.Visible&(int64(1)<<2) == 0 {
		t.Fatal("discovered cell must become visible")
	}
	disc := paradoxPackets(*sent, 0, 2845)
	if len(disc) != 1 || disc[0].body[0] != 1 || disc[0].body[5] != 0 || disc[0].body[6] != 2 {
		t.Fatalf("2845 discovery notice=%+v", disc)
	}

	// 调查券用尽:拒绝并只发通知 + 失败包。
	if err := env.store.ParadoxSave(ctx, 9202, func() characters.ParadoxState {
		st.DiscoveryTickets = 0
		return st
	}()); err != nil {
		t.Fatal(err)
	}
	*sent = nil
	env.plain[2] = 0 // 8 字节布局: area=plain[2], cell=plain[3]
	env.plain[3] = 1
	if _, err := paradoxOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack = paradoxPackets(*sent, 1, 2395)
	if len(ack) != 1 || ack[0].body[0] != 0 || ack[0].body[1] != 22 {
		t.Fatalf("discover without ticket must fail: %+v", ack)
	}
	if got := paradoxPackets(*sent, 0, 488); len(got) != 1 {
		t.Fatalf("failed discover must send notice: %+v", *sent)
	}
	// 已揭示的格子重复调查:不下券且回执成功。
	st2, _ := env.store.ParadoxState(ctx, 9202, time.Now())
	st2.DiscoveryTickets = catalog.ParadoxDiscoveryTickets
	if err := env.store.ParadoxSave(ctx, 9202, st2); err != nil {
		t.Fatal(err)
	}
	*sent = nil
	env.plain[3] = 2
	if _, err := paradoxOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack = paradoxPackets(*sent, 1, 2395)
	if len(ack) != 1 || ack[0].body[0] != 1 {
		t.Fatalf("repeat discover must accept: %+v", ack)
	}
	st3, _ := env.store.ParadoxState(ctx, 9202, time.Now())
	if st3.DiscoveryTickets != catalog.ParadoxDiscoveryTickets {
		t.Fatalf("repeat discover must not spend ticket: %d", st3.DiscoveryTickets)
	}
}

func TestParadoxEntryClearsCenterInOrder(t *testing.T) {
	env, sent := newParadoxEnv(t, 9203)
	ctx := context.Background()
	env.op = 2396
	env.raw = make([]byte, 29)
	body := make([]byte, 16)
	body[1] = 0 // region
	body[2] = 0 // row(area)
	body[3] = 3 // column(cell = 中心)
	env.plain = body
	if _, err := paradoxOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack := paradoxPackets(*sent, 1, 2396)
	if len(ack) != 1 || len(ack[0].body) != 10 || ack[0].body[0] != 1 || ack[0].body[5] != 0 || ack[0].body[6] != 3 {
		t.Fatalf("2396 ack=%+v", ack)
	}
	st, _ := env.store.ParadoxState(ctx, 9203, time.Now())
	if st.Cleared&(int64(1)<<uint(0*catalog.ParadoxCells+3)) == 0 {
		t.Fatal("area 0 center must be cleared")
	}
	// 跳过区 1 直接进区 2 中心:拒绝。
	*sent = nil
	body[2] = 2
	if _, err := paradoxOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack = paradoxPackets(*sent, 1, 2396)
	if len(ack) != 1 || ack[0].body[0] != 0 || ack[0].body[1] != 22 {
		t.Fatalf("skipping center must fail: %+v", ack)
	}
	// 区 1 中心(前一区已通)允许。
	*sent = nil
	body[2] = 1
	if _, err := paradoxOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack = paradoxPackets(*sent, 1, 2396)
	if len(ack) != 1 || ack[0].body[0] != 1 {
		t.Fatalf("area 1 center must open: %+v", ack)
	}
}

func TestParadoxHuntQuotaAndFameGate(t *testing.T) {
	env, sent := newParadoxEnv(t, 9204)
	ctx := context.Background()
	env.op = 2399
	env.raw = make([]byte, 21)
	env.plain = make([]byte, 8)
	env.plain[1] = 0
	// 名望不足:失败包 + 提示。
	if _, err := paradoxOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack := paradoxPackets(*sent, 1, 2399)
	if len(ack) != 1 || ack[0].body[0] != 0 || ack[0].body[1] != 22 {
		t.Fatalf("hunt without fame must fail: %+v", ack)
	}
	notice := paradoxPackets(*sent, 0, 488)
	if len(notice) != 1 {
		t.Fatalf("hunt fail must send 488 notice")
	}
	// 每日次数用尽:即使名望不足也先报次数耗尽。
	st, _ := env.store.ParadoxState(ctx, 9204, time.Now())
	st.HuntCount = paradoxHuntDailyQuota
	if err := env.store.ParadoxSave(ctx, 9204, st); err != nil {
		t.Fatal(err)
	}
	*sent = nil
	if _, err := paradoxOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack = paradoxPackets(*sent, 1, 2399)
	if len(ack) != 1 || ack[0].body[0] != 0 {
		t.Fatalf("exhausted quota must fail: %+v", ack)
	}
}

func TestParadoxShortcutMoveSwitchesRegionAndBookmarks(t *testing.T) {
	env, sent := newParadoxEnv(t, 9205)
	ctx := context.Background()
	env.op = 2400
	env.raw = make([]byte, 21)
	env.plain = make([]byte, 8)
	env.plain[1] = 3 // region index 3
	if _, err := paradoxOpsDispatch(env); err != nil {
		t.Fatal(err)
	}
	ack := paradoxPackets(*sent, 1, 2400)
	if len(ack) != 1 || len(ack[0].body) != 6 || ack[0].body[0] != 1 || ack[0].body[5] != 3 {
		t.Fatalf("2400 ack=%+v", ack)
	}
	st, _ := env.store.ParadoxState(ctx, 9205, time.Now())
	if st.Region != 3 || st.Bookmark != 3 {
		t.Fatalf("region=%d bookmark=%d want 3/3", st.Region, st.Bookmark)
	}
	if st.Visible != characters.ParadoxInitialVisible || st.Cleared != 0 {
		t.Fatalf("region switch must reset board: visible=%x cleared=%x", st.Visible, st.Cleared)
	}
	// 2845 应报告快捷区域(存在书签)。
	var shortcut []byte
	for _, p := range paradoxPackets(*sent, 0, 2845) {
		shortcut = p.body
	}
	if len(shortcut) != 12 || shortcut[0] != 1 || shortcut[1] != 3 || shortcut[2] != 3 {
		t.Fatalf("shortcut regions body=%v", shortcut)
	}
}
