package main

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
	"encoding/binary"
	"golang.org/x/text/encoding/simplifiedchinese"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Optional end-to-end replay of the Dec 30 report. Work on a private copy.
func TestReportedCharacter567Offline(t *testing.T) {
	dir, snap := os.Getenv("DNF_TEST_CATALOG_DIR"), os.Getenv("DNF_TEST_REPORTED_567")
	if dir == "" || snap == "" {
		t.Skip("requires the reported offline checkpoint")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	raw, err := os.ReadFile(snap)
	check(err)
	path := filepath.Join(t.TempDir(), "copy.sqlite")
	check(os.WriteFile(path, raw, 0600))
	store, err := characters.Open(path)
	check(err)
	defer store.Close()
	check(store.OpenGameplay(ctx))
	check(store.OpenQuestsAndWallets(ctx))
	check(store.OpenPass567(ctx))
	roles, err := store.List(ctx)
	check(err)
	var r characters.Role
	for _, v := range roles {
		if v.Profession == 17 && v.Growth == 1 {
			r = v
			break
		}
	}
	if r.ID == 0 {
		t.Fatal("missing breaker")
	}
	now := time.Now()
	msg, delivered, err := store.CarnivalMissionStatus(ctx, r.ID, now, 1)
	check(err)
	if !delivered || !strings.Contains(msg, "214") || !strings.Contains(msg, "已领取") {
		t.Fatal(msg)
	}
	open := func(name string) *pvf.Archive {
		a, e := pvf.OpenScriptCache(filepath.Join(dir, name))
		check(e)
		a.SetPermanentItems(true)
		t.Cleanup(func() { a.Close() })
		return a
	}
	tix, err := catalog.ImportUpgradeTicketCatalog(open("scripts-conquest.db"))
	check(err)
	defs, err := catalog.LoadCharacterPasses567(open("events-56715.db"))
	check(err)
	p, err := characters.NewPassPlan567(defs[802], tix)
	check(err)
	var notices []string
	s := activitySession{v567: true, role: r.ID, store: store, observed: now, eligiblePass567: p, passes567: map[uint32]*characters.PassPlan567{802: p}, attendance: localAttendanceSession{plan: new(localAttendancePlan)}, send: func(kind byte, id uint16, b []byte) error {
		if id == 12 {
			n := int(binary.LittleEndian.Uint32(b[4:]))
			v, e := simplifiedchinese.GBK.NewDecoder().String(string(b[8 : 8+n]))
			check(e)
			notices = append(notices, v)
		}
		return nil
	}}
	command := func(text, want string) {
		t.Helper()
		chat, err := simplifiedchinese.GBK.NewEncoder().String(text)
		check(err)
		buf := make([]byte, (11+len(chat)+15)&^15)
		binary.LittleEndian.PutUint16(buf[1:], uint16(r.ID))
		binary.LittleEndian.PutUint32(buf[7:], uint32(len(chat)))
		copy(buf[11:], chat)
		notices = nil
		ok, e := s.handle(17, buf, 1, now)
		check(e)
		if !ok || !strings.Contains(strings.Join(notices, " "), want) {
			t.Fatal(text, notices)
		}
	}
	mailbox := func() int { m, e := store.PendingCNMail(ctx, r.ID, true); check(e); return len(m) }
	old := mailbox()
	command("通行券", "尚未绑定")
	command("通行券 免费开通", "尚未指定")
	command("通行券 绑定", "登录1/1")
	command("通行券 免费开通", "尊享")
	command("通行券 任务", "登录1/1")
	command("通行券 全领", "共2封")
	command("通行券 全领", "没有未领取")
	if mailbox() != old+2 {
		t.Fatal("duplicate mail")
	}
	history, err := catalog.LoadHistoryShop567(filepath.Join(dir, "history-shop-56715.json"), tix)
	check(err)
	if handled, e := s.history567("历史礼包 光环 1", history, nil, nil, r, true); !handled || e != nil {
		t.Fatal(e)
	}
	var font catalog.HistoryProduct567
	for _, x := range history {
		if x.Kind == "[waste]" {
			font = x
			break
		}
	}
	if font.ItemID == 0 {
		t.Fatal("missing font")
	}
	for n := 0; n < 2; n++ {
		notices = nil
		handled, e := s.history567("免费领取 "+strconv.Itoa(int(font.CommodityID)), history, nil, nil, r, true)
		check(e)
		if !handled || len(notices) != 1 || !strings.Contains(notices[0], []string{"已免费领取", "已经领取过"}[n]) {
			t.Fatal(notices)
		}
	}
}
