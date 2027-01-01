package gamewire

import (
	"encoding/binary"
	"testing"
)

func TestDnlOwnTownTemplateShape(t *testing.T) {
	tpl := DnlOwnTownTemplate()
	if len(tpl) != 928 {
		t.Fatalf("template len=%d want 928", len(tpl))
	}
	if binary.LittleEndian.Uint32(tpl[20:24]) != 10 {
		t.Fatalf("template building count=%d", binary.LittleEndian.Uint32(tpl[20:24]))
	}
	if binary.LittleEndian.Uint32(tpl[274:278]) != 30 {
		t.Fatalf("template decoration count=%d", binary.LittleEndian.Uint32(tpl[274:278]))
	}
	items, _, _ := dnlGatherTemplateItems(tpl, 878)
	if len(items) != 7 {
		t.Fatalf("template gather items=%d want 7", len(items))
	}
}

func TestDnlOwnTownBodyRebuildsLayoutAndTheme(t *testing.T) {
	params := DnlOwnTownParams{
		Background: 5, Weather: 3, Tile: 7,
		Buildings: []DnlOwnTownBuilding{
			{Type: 5, X: 9, Y: 3, Level: 2},
			{Type: 7, X: 17, Y: 0, Level: 1},
			{Type: 2, X: 4, Y: 6, Level: 3},
		},
		Decorations: []DnlOwnTownDecoration{{Index: 10, X: 25, Y: 30}},
		WaveNext:    1700000000,
	}
	body := DnlOwnTownBody(params)
	// 24 头部 + 3×25 建筑 + 4 装饰数 + 20 装饰 + 50 尾部
	if len(body) != 24+3*25+4+20+50 {
		t.Fatalf("len=%d", len(body))
	}
	if got := binary.LittleEndian.Uint32(body[8:12]); got != 5 {
		t.Fatalf("background=%d want 5", got)
	}
	if got := binary.LittleEndian.Uint32(body[12:16]); got != 3 {
		t.Fatalf("weather=%d want 3", got)
	}
	if got := binary.LittleEndian.Uint32(body[16:20]); got != 7 {
		t.Fatalf("tile=%d want 7", got)
	}
	if got := binary.LittleEndian.Uint32(body[20:24]); got != 3 {
		t.Fatalf("building count=%d want 3", got)
	}
	for i, want := range params.Buildings {
		off := 24 + i*25
		got := [4]uint32{
			binary.LittleEndian.Uint32(body[off : off+4]),
			binary.LittleEndian.Uint32(body[off+4 : off+8]),
			binary.LittleEndian.Uint32(body[off+8 : off+12]),
			binary.LittleEndian.Uint32(body[off+12 : off+16]),
		}
		if got != [4]uint32{want.Type, want.X, want.Y, want.Level} {
			t.Fatalf("building[%d]=%v want %+v", i, got, want)
		}
	}
	decoAt := 24 + 3*25
	if got := binary.LittleEndian.Uint32(body[decoAt : decoAt+4]); got != 1 {
		t.Fatalf("decoration count=%d want 1", got)
	}
	if got := [3]uint32{
		binary.LittleEndian.Uint32(body[decoAt+4 : decoAt+8]),
		binary.LittleEndian.Uint32(body[decoAt+8 : decoAt+12]),
		binary.LittleEndian.Uint32(body[decoAt+12 : decoAt+16]),
	}; got != [3]uint32{10, 25, 30} {
		t.Fatalf("decoration=%v", got)
	}
	// 尾部时间戳(模板偏移 916 -> 尾部 +38)写入了新的刷新波次。
	tailStart := decoAt + 4 + 20
	if got := binary.LittleEndian.Uint32(body[tailStart+38 : tailStart+42]); got != 1700000000 {
		t.Fatalf("wave timestamp=%d want 1700000000", got)
	}
	// 未采集时采集列表保持 7 项。
	if got := body[tailStart+16]; got != 7 {
		t.Fatalf("gather count=%d want 7", got)
	}
}

func TestDnlOwnTownBodyPrunesCollectedSlots(t *testing.T) {
	params := DnlOwnTownParams{
		Background: 10, Weather: 9, Tile: 10,
		Buildings: []DnlOwnTownBuilding{{Type: 5, X: 9, Y: 3, Level: 1}},
		WaveNext:  1800000000,
		Collected: map[byte]bool{1: true, 5: true, 10: true},
	}
	body := DnlOwnTownBody(params)
	// 7 项中剔除 3 个已采点位 -> 4 项。
	tailStart := 24 + 25 + 4
	// 尾部布局: c1(1) + wave?(1) + pad(14) = 16 字节后是 relCntPos。
	if got := body[tailStart+16]; got != 4 {
		t.Fatalf("gather count=%d want 4", got)
	}
	aliveStart := tailStart + 17
	slots := []byte{body[aliveStart], body[aliveStart+3], body[aliveStart+6], body[aliveStart+9]}
	want := []byte{0, 3, 4, 6}
	for i := range want {
		if slots[i] != want[i] {
			t.Fatalf("alive slots=%v want %v", slots, want)
		}
	}
	// 重建后时间戳紧跟存活项之后。
	tsAt := aliveStart + 4*3
	if got := binary.LittleEndian.Uint32(body[tsAt : tsAt+4]); got != 1800000000 {
		t.Fatalf("pruned wave timestamp=%d want 1800000000", got)
	}
}

func TestDnlUnlockAndEntryStateBodies(t *testing.T) {
	if got := DnlUnlockBody(nil, nil, nil); len(got) != 3 || got[0] != 0 || got[1] != 0 || got[2] != 0 {
		t.Fatalf("empty unlock body=%x", got)
	}
	got := DnlUnlockBody([]byte{2, 4}, []byte{1}, []byte{9, 10})
	want := []byte{2, 2, 4, 1, 1, 2, 9, 10}
	if string(got) != string(want) {
		t.Fatalf("unlock body=%x want %x", got, want)
	}
	if got := DnlEntryStateBody(); len(got) != 8 || got[0] != 1 {
		t.Fatalf("entry state=%x", got)
	}
}
