package gamewire

import (
	"encoding/binary"
	"testing"
)

func TestDecodeExplorerQuerySeparatesLegacyAndOverview(t *testing.T) {
	// 56.7.15 mode 0: u16 角色号 13 + u32 模式 0 + 10 个零。
	mode0 := make([]byte, 16)
	binary.LittleEndian.PutUint16(mode0, 13)
	q, err := DecodeExplorerQuery(mode0)
	if err != nil || q.Character != 13 || q.Mode != 0 {
		t.Fatalf("mode0 = %+v, %v", q, err)
	}
	// mode 2(名单)与旧版 55.9 的 u16 角色 + u8 mode=2 形状一致。
	mode2 := make([]byte, 16)
	binary.LittleEndian.PutUint16(mode2, 13)
	binary.LittleEndian.PutUint32(mode2[2:], 2)
	q, err = DecodeExplorerQuery(mode2)
	if err != nil || q.Character != 13 || q.Mode != 2 {
		t.Fatalf("mode2 = %+v, %v", q, err)
	}
	if _, err = DecodeExplorerQuery(mode2[:6]); err != nil {
		t.Fatalf("6-byte query: %v", err)
	}
	if _, err = DecodeExplorerQuery(make([]byte, 20)); err == nil {
		t.Fatal("unexpected length must be rejected")
	}
	mode2[5] = 1
	if _, err = DecodeExplorerQuery(mode2); err == nil {
		t.Fatal("non-zero padding must be rejected")
	}
}

func TestExplorerOverviewLayoutMatchesCN115Log(t *testing.T) {
	q := ExplorerQuery{Character: 13, Mode: 0}
	body, err := ExplorerOverview(q, 0, 0, 20261231, make([]byte, 8), 12, 1234, 3,
		map[byte][2]uint32{0: {4, 50}}, map[uint32]uint32{10348588: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != 8357 {
		t.Fatalf("overview length = %d, want 8357 (C# log semantic bytes)", len(body))
	}
	if body[0] != 1 || binary.LittleEndian.Uint32(body[1:5]) != 0 || body[5] != 0 || binary.LittleEndian.Uint16(body[10:12]) != 13 {
		t.Fatalf("identity mismatch: %x", body[:12])
	}
	if binary.LittleEndian.Uint32(body[12:16]) != 20261231 {
		t.Fatal("created date offset")
	}
	if binary.LittleEndian.Uint32(body[20:24]) != ExplorerShopBlobLength {
		t.Fatal("state blob length offset")
	}
	state := body[24 : 24+ExplorerShopBlobLength]
	if binary.LittleEndian.Uint32(state[0:4]) != 12 || binary.LittleEndian.Uint64(state[8:16]) != 1234 || binary.LittleEndian.Uint16(state[68:70]) != 3 {
		t.Fatal("state header mismatch")
	}
	if binary.LittleEndian.Uint32(state[72:76]) != 4 || binary.LittleEndian.Uint32(state[76:80]) != 50 {
		t.Fatal("wallet offset mismatch")
	}
	if binary.LittleEndian.Uint32(state[112:116]) != 10348588 || binary.LittleEndian.Uint32(state[116:120]) != 2 {
		t.Fatal("purchase offset mismatch")
	}
	// name length 8 紧跟在 8304 blob 之后
	if binary.LittleEndian.Uint32(body[24+ExplorerShopBlobLength:28+ExplorerShopBlobLength]) != 8 {
		t.Fatal("name length offset")
	}
}

func TestExplorerRosterAndBookReplies(t *testing.T) {
	roster := make([]byte, ExplorerRosterLength)
	body, err := ExplorerRoster(ExplorerQuery{Character: 13, Mode: 2}, 0, 0, roster)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != 5534 {
		t.Fatalf("roster length = %d, want 5534", len(body))
	}
	if binary.LittleEndian.Uint32(body[1:5]) != 2 || binary.LittleEndian.Uint32(body[12:16]) != ExplorerRosterLength {
		t.Fatal("roster header mismatch")
	}
	if got := ExplorerBookReply(true, 0, 1, 100261068, 3); len(got) != 13 || got[0] != 1 || binary.LittleEndian.Uint32(got[9:13]) != 100261068 {
		t.Fatalf("book reply = %x", got)
	}
	if got := ExplorerBookReply(false, 0, 1, 0, 3); len(got) != 15 || got[0] != 0 || binary.LittleEndian.Uint16(got[1:3]) != 3 {
		t.Fatalf("book failure = %x", got)
	}
	state := ExplorerBookState(1, []uint32{100261068}, []uint32{0})
	if binary.LittleEndian.Uint32(state[0:4]) != 1 || binary.LittleEndian.Uint32(state[4:8]) != 1 || binary.LittleEndian.Uint32(state[8:12]) != 100261068 || binary.LittleEndian.Uint32(state[12:16]) != 1 || binary.LittleEndian.Uint32(state[16:20]) != 0 {
		t.Fatalf("book state = %x", state)
	}
	rep := ExplorerBookReply(true, 0, 1, 100261068, 3)
	if len(rep) != 13 {
		t.Fatal(rep)
	}
}

func TestExplorerCharacterRowCandidateOffsets(t *testing.T) {
	row, err := ExplorerCharacterRow(7, 2, 55, 55, []byte("Tester"), 0, 3, 115, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(row) != 52 || row[0] != 7 || row[1] != 2 || binary.LittleEndian.Uint32(row[4:8]) != 55 || binary.LittleEndian.Uint32(row[8:12]) != 115 {
		t.Fatalf("candidate header = %x", row[:12])
	}
	if string(row[20:26]) != "Tester" || row[42] != 0 || binary.LittleEndian.Uint16(row[44:46]) != 3 || binary.LittleEndian.Uint32(row[48:52]) != 115 {
		t.Fatalf("candidate tail = %x", row[20:])
	}
	normal, err := ExplorerCharacterRow(7, 2, 55, 66, []byte("Tester"), 0, 3, 115, false)
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint32(normal[8:12]) != 66 || string(normal[12:18]) != "Tester" {
		t.Fatalf("normal row = %x", normal[:20])
	}
}

func TestDecodeExplorerRegistrations(t *testing.T) {
	book := make([]byte, 16)
	binary.LittleEndian.PutUint32(book[5:9], 1)
	binary.LittleEndian.PutUint32(book[10:14], 25)
	req, err := DecodeExplorerBookRegistration(book)
	if err != nil || req.Book != 1 || req.Slot != 25 || req.Space != 0 {
		t.Fatalf("book reg = %+v, %v", req, err)
	}
	purchase := make([]byte, 16)
	purchase[0] = 2
	binary.LittleEndian.PutUint32(purchase[1:5], 10348588)
	binary.LittleEndian.PutUint32(purchase[5:9], 3)
	p, err := DecodeExplorerPurchase(purchase)
	if err != nil || p.Shop != 2 || p.Item != 10348588 || p.Quantity != 3 {
		t.Fatalf("purchase = %+v, %v", p, err)
	}
	class := make([]byte, 16)
	class[0], class[1] = 7, 2|(3<<4)
	c, err := DecodeExplorerClass(class)
	if err != nil || c.Job != 7 || c.Growth != 2 || c.Awakening != 3 {
		t.Fatalf("class = %+v, %v", c, err)
	}
	reg := make([]byte, 8)
	binary.LittleEndian.PutUint32(reg[1:5], 55)
	reg[5], reg[6] = 7, 2|(3<<4)
	r, err := DecodeExplorerCharacterRegistration(reg)
	if err != nil || r.Character != 55 || r.Class.Job != 7 || r.Class.Growth != 2 || r.Class.Awakening != 3 {
		t.Fatalf("char reg = %+v, %v", r, err)
	}
}
