package gamewire

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestCompatCubeContractCodecs(t *testing.T) {
	req := make([]byte, 16)
	req[0], req[1] = 7, 3
	opaque, selection, err := ParseCubeContract(req)
	if err != nil || opaque != 7 || selection != 3 {
		t.Fatalf("parse: %v %d %d", err, opaque, selection)
	}
	reply := CubeContractReply(7, 3)
	if len(reply) != 16 || reply[0] != 1 || reply[1] != 7 || reply[2] != 3 {
		t.Fatalf("reply %x", reply)
	}
	snap := CubeContractSnapshot(9, 4)
	if !bytes.Equal(snap, []byte{9, 4, 0, 0, 0, 0, 0, 0}) {
		t.Fatalf("snap %x", snap)
	}
	if _, _, err := ParseCubeContract(make([]byte, 15)); err == nil {
		t.Fatal("short cube request accepted")
	}
}

func TestCompatNpcFavorCodecs(t *testing.T) {
	gift := make([]byte, 8)
	gift[0], gift[5] = 2, 0
	binary.LittleEndian.PutUint32(gift[1:], 500)
	binary.LittleEndian.PutUint16(gift[6:], 12)
	r, err := ParseNpcFavor(gift)
	if err != nil || r.Operation != 2 || r.Npc != 500 || r.Space != 0 || r.Slot != 12 {
		t.Fatalf("gift parse %+v %v", r, err)
	}
	dye := make([]byte, 16)
	dye[0], dye[5], dye[6], dye[7], dye[8], dye[9] = 1, 2, 0, 3, 1, 9
	binary.LittleEndian.PutUint32(dye[1:], 500)
	d, err := ParseNpcFavor(dye)
	if err != nil || d.Operation != 1 || len(d.Colors) != 2 || d.Colors[0] != (NpcFavorColor{0, 3}) {
		t.Fatalf("dye parse %+v %v", d, err)
	}
	g := NpcFavorGiftResult(2, 500, 5, 42, 9)
	if len(g) != 16 || g[0] != 1 || g[1] != 2 || binary.LittleEndian.Uint16(g[6:]) != 5 || binary.LittleEndian.Uint32(g[8:]) != 42 || g[12] != 9 {
		t.Fatalf("gift result %x", g)
	}
	dy := NpcFavorDyeResult(500, []NpcFavorColor{{0, 3}, {3, 1}})
	if len(dy) != 16 || dy[0] != 1 || dy[1] != 1 || dy[6] != 2 || dy[7] != 0 || dy[8] != 3 {
		t.Fatalf("dye result %x", dy)
	}
	snap := NpcFavorSnapshot([]NpcFavorEntry{{Npc: 500, Point: 100, Opaque: 1, Colors: []NpcFavorColor{{0, 2}}}})
	if len(snap)%8 != 0 || snap[0] != 1 || binary.LittleEndian.Uint32(snap[1:]) != 500 {
		t.Fatalf("snapshot %x", snap)
	}
}

func TestCompatRosterBackgroundCodecs(t *testing.T) {
	body := make([]byte, 16)
	body[0] = 1
	binary.LittleEndian.PutUint16(body[1:], 21)
	binary.LittleEndian.PutUint16(body[3:], 4)
	bg, page, err := ParseRosterBackground(body)
	if err != nil || bg != (RosterBackground{1, 21}) || page != 4 {
		t.Fatalf("parse %+v %d %v", bg, page, err)
	}
	body[0] = 2
	if _, _, err := ParseRosterBackground(body); err == nil {
		t.Fatal("category 2 accepted")
	}
	var sel [5]RosterBackground
	sel[4] = RosterBackground{1, 21}
	out := RosterBackgroundRestore(sel, []RosterBackgroundOwned{{RosterBackground{1, 21}, 123}}, 0)
	if len(out) != 5*7+2+7 || out[4*7] != 1 || binary.LittleEndian.Uint16(out[4*7+1:]) != 21 {
		t.Fatalf("restore %x", out)
	}
}

func TestCompatSkinSlotCodecs(t *testing.T) {
	body := make([]byte, 16)
	binary.LittleEndian.PutUint16(body, 0xffff)
	binary.LittleEndian.PutUint16(body[2:], 33)
	src, slot, err := ParseSkinSlot(body)
	if err != nil || src != -1 || slot != 33 {
		t.Fatalf("parse %d %d %v", src, slot, err)
	}
	binary.LittleEndian.PutUint16(body[2:], 12)
	if _, _, err := ParseSkinSlot(body); err == nil {
		t.Fatal("bad slot accepted")
	}
	ok := SkinSlotResult(11, 0)
	if len(ok) != 16 || ok[0] != 1 || binary.LittleEndian.Uint16(ok[1:]) != 11 {
		t.Fatalf("result %x", ok)
	}
	fail := SkinSlotResult(11, 5)
	if fail[0] != 0 || binary.LittleEndian.Uint16(fail[1:]) != 5 || binary.LittleEndian.Uint16(fail[3:]) != 11 {
		t.Fatalf("failure %x", fail)
	}
}

func TestCompatWeiyangFundingCodecs(t *testing.T) {
	body := []byte{0, 0x40, 0x42, 0x0f, 0}
	v, err := ParseWeiyangFunding(body)
	if err != nil || v != 1000000 {
		t.Fatalf("parse %d %v", v, err)
	}
	ok := WeiyangFundingResultPadded(true, 0)
	if len(ok) != 16 || ok[0] != 1 {
		t.Fatalf("ok %x", ok)
	}
	bad := WeiyangFundingResultPadded(false, 0x5f)
	if len(bad) != 16 || bad[0] != 0 || binary.LittleEndian.Uint16(bad[1:]) != 0x5f {
		t.Fatalf("bad %x", bad)
	}
}

func TestCompatWishItemsCodecs(t *testing.T) {
	body := []byte{1, 2, 0, 0, 0, 0, 0x11, 0, 0, 0}
	kind, items, err := ParseWishItems(body)
	if err != nil || kind != 1 || len(items) != 2 || items[1] != 0x11 {
		t.Fatalf("parse %d %v %v", kind, items, err)
	}
	dup := []byte{0, 2, 1, 0, 0, 0, 1, 0, 0, 0}
	if _, _, err := ParseWishItems(dup); err == nil {
		t.Fatal("duplicate accepted")
	}
	snap := WishItemsSnapshot([]uint32{1}, []uint32{2, 3})
	want := []byte{2, 0, 1, 1, 0, 0, 0, 1, 2, 2, 0, 0, 0, 3, 0, 0, 0}
	if !bytes.Equal(snap, want) {
		t.Fatalf("snapshot %x", snap)
	}
	if !bytes.Equal(WishItemsSaved(true), []byte{1}) || !bytes.Equal(WishItemsSaved(false), []byte{0, 1, 0}) {
		t.Fatal("saved")
	}
}

func TestCompatItemTransformationCodecs(t *testing.T) {
	body := make([]byte, 16)
	body[0] = 0
	binary.LittleEndian.PutUint16(body[1:], 7)
	binary.LittleEndian.PutUint32(body[3:], 12345)
	binary.LittleEndian.PutUint16(body[7:], 9)
	body[9] = 0xff
	r, err := ParseItemTransformation(body)
	if err != nil || r.TargetSlot != 7 || r.TargetItem != 12345 || r.TicketSlot != 9 || r.Selection != 0xff {
		t.Fatalf("parse %+v %v", r, err)
	}
	choice := make([]byte, 16)
	choice[1] = 0
	binary.LittleEndian.PutUint16(choice[2:], 4)
	binary.LittleEndian.PutUint16(choice[4:], 8)
	binary.LittleEndian.PutUint32(choice[6:], 777)
	c, err := ParseChoiceTransformation(choice)
	if err != nil || c.TargetSlot != 4 || c.TicketSlot != 8 || c.ChosenItem != 777 {
		t.Fatalf("choice %+v %v", c, err)
	}
	if f := ChoiceTransformFailure(3); f[0] != 0 || binary.LittleEndian.Uint16(f[1:]) != 3 {
		t.Fatalf("failure %x", f)
	}
	s := ChoiceTransformSuccess(0, 4)
	if s[0] != 1 || s[5] != 0 || binary.LittleEndian.Uint16(s[6:]) != 4 {
		t.Fatalf("success %x", s)
	}
}

func TestCompatAvatarRecastAndAssaultCodecs(t *testing.T) {
	body := make([]byte, 16)
	binary.LittleEndian.PutUint16(body, 1)
	binary.LittleEndian.PutUint16(body[2:], 3)
	binary.LittleEndian.PutUint32(body[4:], 4321)
	binary.LittleEndian.PutUint16(body[8:], 9)
	req, err := ParseAvatarRecast(body)
	if err != nil || req.Mode != 1 || len(req.Sources) != 1 || req.Sources[0].Item != 4321 || req.Option != 9 {
		t.Fatalf("recast %+v %v", req, err)
	}
	sel := make([]byte, 8)
	binary.LittleEndian.PutUint32(sel, 1234)
	d, ok := ParseAssaultSelection(sel)
	if !ok || d != 1234 {
		t.Fatalf("assault parse %d %v", d, ok)
	}
	rep := AssaultSelection(1234, 2)
	if rep[0] != 1 || binary.LittleEndian.Uint32(rep[1:]) != 1234 || binary.LittleEndian.Uint32(rep[5:]) != 2 {
		t.Fatalf("selection %x", rep)
	}
	if !bytes.Equal(AssaultFailure(), []byte{0, 236, 0}) {
		t.Fatal("assault failure")
	}
}

func TestCompatRubySkyAndSkillCodecs(t *testing.T) {
	claim := make([]byte, 20)
	for i := 0; i < 5; i++ {
		binary.LittleEndian.PutUint32(claim[i*4:], uint32(i))
	}
	slots, err := ParseRubyClaim(claim)
	if err != nil || len(slots) != 5 {
		t.Fatalf("claim %v %v", slots, err)
	}
	comp := make([]byte, 25)
	binary.LittleEndian.PutUint32(comp[1:], 2)
	binary.LittleEndian.PutUint32(comp[5:], 3)
	binary.LittleEndian.PutUint32(comp[9:], 4)
	cs, err := ParseRubyCompound(comp)
	if err != nil || len(cs) != 2 || cs[1] != 4 {
		t.Fatalf("compound %v %v", cs, err)
	}
	acct := RubyCurseAccount([]int32{5, -1}, []int32{2}, 1, 0)
	if len(acct) != 4+8+4+4+1+1+4 {
		t.Fatalf("account %x", acct)
	}
	if len(SkyStartSuccess(1, 99)) != 13 || len(SkyAccelerateSuccess(1, 60, 30)) != 15 || len(SkyRewardSuccess(nil)) != 47 || len(SkyInfoBody(1, 2, 3, 4, [5]byte{})) != 19 {
		t.Fatal("sky lengths")
	}
	commands := []byte{1, 0x34, 0x12, 2, 9, 8, 0, 0}
	cmds, err := ParseSkillCommands(commands)
	if err != nil || len(cmds) != 1 || !bytes.Equal(cmds[0x1234], []byte{9, 8}) {
		t.Fatalf("commands %v %v", cmds, err)
	}
	preset := make([]byte, 16)
	preset[0] = 1
	for i := 1; i < 15; i++ {
		preset[i] = byte(i)
	}
	p, err := SkillPreset(preset)
	if err != nil || len(p) != 14 || p[0] != 1 {
		t.Fatalf("preset %x %v", p, err)
	}
	if out := SkillPresets(p, p); len(out) != 28 {
		t.Fatalf("presets %d", len(out))
	}
}

func TestCompatMiscEncoders(t *testing.T) {
	if b := CompatFail16(19); len(b) != 16 || b[0] != 0 || binary.LittleEndian.Uint16(b[1:]) != 19 {
		t.Fatalf("fail16 %x", b)
	}
	if b := CompatFail8(1); len(b) != 8 || binary.LittleEndian.Uint16(b[1:]) != 1 {
		t.Fatalf("fail8 %x", b)
	}
	if b := CompatFail3(0x1234); !bytes.Equal(b, []byte{0, 0x34, 0x12}) {
		t.Fatalf("fail3 %x", b)
	}
	if b := OptionGrowthFailure(19); len(b) != 3 || b[0] != 0 {
		t.Fatalf("option fail %x", b)
	}
	if b := OptionTransferSuccess(true, 1); len(b) != 2 || b[0] != 1 || b[1] != 1 {
		t.Fatalf("transfer %x", b)
	}
	if b := EliteSelection522(2, [3]int32{225, 226, 227}); len(b) != 522 || b[0] != 1 || binary.LittleEndian.Uint32(b[28:]) != 225 {
		t.Fatalf("elite selection %x", b[:40])
	}
	if b := OculusStateInfo(1, 2, 3, 4, 5, 6); len(b) != 15 || binary.LittleEndian.Uint32(b) != 1 {
		t.Fatalf("oculus %x", b)
	}
	if b := TotalWarStartFailure(1, 2, [4]int32{3, 4, 5, 6}); len(b) != 23 || binary.LittleEndian.Uint32(b[3:]) != 2 {
		t.Fatalf("totalwar %x", b)
	}
	if b := DungeonStartFailure23(1, 0, [4]int32{}); len(b) != 23 {
		t.Fatal("dungeon failure length")
	}
	if b := MeisterStartFailure(1, [4]int32{}); len(b) != 19 {
		t.Fatal("meister failure length")
	}
}

func TestCompatConquest115Codecs(t *testing.T) {
	if b := ConquestStartReply(true, 0); len(b) != 1 || b[0] != 1 {
		t.Fatalf("start ok %x", b)
	}
	f := ConquestStartReply(false, 67)
	if len(f) != 19 || f[0] != 0 || binary.LittleEndian.Uint16(f[1:]) != 67 || binary.LittleEndian.Uint32(f[3:]) != 0xffffffff {
		t.Fatalf("start fail %x", f)
	}
	if b := WorldBossModeBody(1); len(b) != 4 || binary.LittleEndian.Uint32(b) != 1 {
		t.Fatalf("mode %x", b)
	}
	g := WorldBossGaugeBody(3, 123, 4, 456)
	if len(g) != 24 || binary.LittleEndian.Uint32(g[0:]) != 3 || binary.LittleEndian.Uint64(g[4:]) != 123 || binary.LittleEndian.Uint32(g[12:]) != 4 || binary.LittleEndian.Uint64(g[16:]) != 456 {
		t.Fatalf("gauge %x", g)
	}
	r := WorldBossRecordBody(1, 10, 20, 30, 5, 100, true, false)
	if len(r) != 38 || binary.LittleEndian.Uint32(r[0:]) != 1 || binary.LittleEndian.Uint64(r[4:]) != 10 || r[0x24] != 1 || r[0x25] != 0 {
		t.Fatalf("record %x", r)
	}
	d := DreamTowerTownInfoBody(777, 0, []DreamTowerFloor{{Cleared: true, Progress: 5000, Score: 99}})
	if len(d) != 279 || binary.LittleEndian.Uint64(d[0:]) != 777 || binary.LittleEndian.Uint32(d[8:]) != 1 || d[0x0c] != 1 || binary.LittleEndian.Uint32(d[0x0d:]) != 5000 || binary.LittleEndian.Uint64(d[0x11:]) != 99 {
		t.Fatalf("dreamtower %x", d[:32])
	}
	if binary.LittleEndian.Uint32(d[0xcf+1:]) != 0xffffffff {
		t.Fatalf("dreamtower tail %x", d[0xcf:0xcf+9])
	}
	m := DreamTowerMilestonesBody(3)
	if len(m) != 40 || binary.LittleEndian.Uint32(m[8:]) != 2 || binary.LittleEndian.Uint32(m[12:]) != 0xffffffff {
		t.Fatalf("milestones %x", m)
	}
}
