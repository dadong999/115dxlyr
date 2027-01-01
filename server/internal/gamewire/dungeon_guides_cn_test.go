package gamewire

import (
	"encoding/binary"
	"testing"
)

func TestDungeonGuideSettingsRoundTrip(t *testing.T) {
	body := make([]byte, 16)
	body[1], body[2] = 0, 5
	binary.LittleEndian.PutUint32(body[4:8], 2)
	binary.LittleEndian.PutUint16(body[8:], 3)
	binary.LittleEndian.PutUint16(body[10:], 7)
	binary.LittleEndian.PutUint16(body[12:], 105)
	binary.LittleEndian.PutUint16(body[14:], 2)
	entries, err := ParseDungeonGuideSettingsCN(body)
	if err != nil || len(entries) != 2 || entries[0] != (DungeonSettingCN{3, 7}) || entries[1] != (DungeonSettingCN{105, 2}) {
		t.Fatalf("entries = %+v, %v", entries, err)
	}
	reply, err := DungeonGuidesSavedCN(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(reply) != 40 || reply[0] != 1 || reply[1] != 0 || reply[2] != 5 || reply[9] != 0 || reply[10] != 1 || binary.LittleEndian.Uint32(reply[13:17]) != 2 {
		t.Fatalf("reply header = %x", reply[:17])
	}
	if binary.LittleEndian.Uint16(reply[17:19]) != 3 || binary.LittleEndian.Uint16(reply[19:21]) != 7 || reply[22] != 3 {
		t.Fatalf("reply row = %x", reply[17:23])
	}
	// 校验失败路径:重复键、越界键、非零填充。
	dup := append([]byte(nil), body...)
	binary.LittleEndian.PutUint16(dup[12:], 3)
	if _, err = ParseDungeonGuideSettingsCN(dup); err == nil {
		t.Fatal("duplicate key accepted")
	}
	bad := make([]byte, 16)
	bad[1], bad[2] = 0, 5
	binary.LittleEndian.PutUint32(bad[4:8], 1)
	binary.LittleEndian.PutUint16(bad[8:], 3)
	binary.LittleEndian.PutUint16(bad[10:], 7)
	bad[12] = 1
	if _, err = ParseDungeonGuideSettingsCN(bad); err == nil {
		t.Fatal("nonzero padding accepted")
	}
	restore, err := DungeonGuidesRestoreCN(entries)
	if err != nil {
		t.Fatal(err)
	}
	if len(restore) != DungeonGuidePromptSize || binary.LittleEndian.Uint16(restore[1:3]) != 1 || restore[3] != 5 || restore[4] != 1 || restore[5] != 1 {
		t.Fatalf("restore header = %x", restore[:7])
	}
	if restore[7] != 0xff || restore[356] != 0xff || binary.LittleEndian.Uint16(restore[7+3*2:]) != 7 || restore[357+3] != 1 || binary.LittleEndian.Uint16(restore[7+105*2:]) != 2 || restore[357+105] != 1 {
		t.Fatalf("restore payload mismatch")
	}
	empty, err := DungeonGuidesRestoreCN(nil)
	if err != nil || empty[5] != 0 {
		t.Fatalf("empty restore presence = %d %v", empty[5], err)
	}
	if len(empty) != 5121 {
		t.Fatal(len(empty))
	}
}

func TestParseOculusGuideImageCN(t *testing.T) {
	req := make([]byte, 8)
	req[1] = 1
	hidden, err := ParseOculusImageCN(req)
	if err != nil || !hidden {
		t.Fatalf("hidden = %v, %v", hidden, err)
	}
	req[2] = 1
	if _, err = ParseOculusImageCN(req); err == nil {
		t.Fatal("invalid padding accepted")
	}
	if _, err = ParseOculusImageCN(make([]byte, 7)); err == nil {
		t.Fatal("short request accepted")
	}
}

func TestDungeonGuidesRestoreAppendsCharacterOptions(t *testing.T) {
	base, err := DungeonGuidesRestoreCN(nil)
	if err != nil {
		t.Fatal(err)
	}
	groups := []CharacterOptionGroupCN{
		{Group: 18, Entries: []DungeonSettingCN{{Key: 2, Value: 7}}},
		{Group: 19},
		{Group: 20},
	}
	body, err := AppendCharacterOptionsCN(base, groups)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != DungeonGuidePromptSize || binary.LittleEndian.Uint16(body[1:3]) != 4 || body[3] != 5 {
		t.Fatalf("header = %x", body[:7])
	}
	// group 18 capacity 6: 532 头, 536 值区(12字节), 548 存在位(6字节)
	if body[532] != 18 || body[533] != 3 || body[534] != 1 || body[535] != 0 {
		t.Fatalf("group 18 header = %x", body[532:536])
	}
	if body[536] != 0xff || body[547] != 0xff || binary.LittleEndian.Uint16(body[536+2*2:]) != 7 || body[548+2] != 1 || body[548] != 0 {
		t.Fatalf("group 18 entries = %x", body[536:554])
	}
	// group 19 起始 554, 头 4 + 128*3 = 388
	if body[554] != 19 || body[555] != 1 || body[556] != 0 || body[558] != 0xff || body[558+255] != 0xff {
		t.Fatalf("group 19 = %x", body[554:562])
	}
	if body[554+388] != 20 || body[554+388+1] != 1 || body[554+388+2] != 0 {
		t.Fatalf("group 20 = %x", body[942:950])
	}
	if _, err = AppendCharacterOptionsCN(base, groups[:2]); err == nil {
		t.Fatal("missing group 20 accepted")
	}
	bad := []CharacterOptionGroupCN{{Group: 18, Entries: []DungeonSettingCN{{Key: 6, Value: 1}}}, {Group: 19}, {Group: 20}}
	if _, err = AppendCharacterOptionsCN(base, bad); err == nil {
		t.Fatal("out-of-capacity group 18 key accepted")
	}
}

func TestParseCharacterOptionsCN(t *testing.T) {
	body := make([]byte, 24)
	body[2] = 19
	binary.LittleEndian.PutUint32(body[4:8], 3)
	binary.LittleEndian.PutUint16(body[8:], 1)
	binary.LittleEndian.PutUint16(body[10:], 5)
	binary.LittleEndian.PutUint16(body[12:], 127)
	binary.LittleEndian.PutUint16(body[14:], 9)
	binary.LittleEndian.PutUint16(body[16:], 2)
	binary.LittleEndian.PutUint16(body[18:], 3)
	group, entries, err := ParseCharacterOptionsCN(body)
	if err != nil || group != 19 || len(entries) != 3 || entries[1] != (DungeonSettingCN{127, 9}) {
		t.Fatalf("parse options = %d %+v %v", group, entries, err)
	}
	body[20] = 1
	if _, _, err = ParseCharacterOptionsCN(body); err == nil {
		t.Fatal("nonzero padding accepted")
	}
	bad := make([]byte, 16)
	bad[2] = 18
	binary.LittleEndian.PutUint32(bad[4:8], 1)
	binary.LittleEndian.PutUint16(bad[8:], 6)
	if _, _, err = ParseCharacterOptionsCN(bad); err == nil {
		t.Fatal("group 18 key beyond capacity accepted")
	}
}
