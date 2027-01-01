package main

import (
	"bytes"
	"context"
	"database/sql"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"testing"
)

func TestQuickAutoActualC2377Scopes567(t *testing.T) {
	ck := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "quick.sqlite")
	s, e := characters.Open(path)
	ck(e)
	var roles [3]characters.Role
	for i := range roles {
		roles[i], e = s.Create(ctx, fmt.Sprintf("Role%d", i), 0, make([]byte, 12))
		ck(e)
	}
	ck(s.Close())
	db, e := sql.Open("sqlite", path)
	ck(e)
	for i, r := range roles {
		account := "account-A"
		if i == 2 {
			account = "account-B"
		}
		_, e = db.Exec("UPDATE characters SET account=? WHERE id=?", account, r.ID)
		ck(e)
	}
	ck(db.Close())
	s, e = characters.Open(path)
	ck(e)
	defer s.Close()
	decode := func(h string) []byte { b, e := hex.DecodeString(h); ck(e); return b }
	group13 := decode("00000d000300000000000100010003000200000000000000")
	acct26 := decode("95011a49010000000000010000000000")
	empty26 := decode("95011a4900000000")
	group12 := decode("48000c000a000000000060090100a0280200800c0300f00a04001c0c0500480d0600fc080700c90008002d0109000100")
	var sent [][]byte
	send := func(kind byte, id uint16, b []byte) error {
		if kind != 0 || id != 2822 {
			return fmt.Errorf("unexpected packet %d/%d", kind, id)
		}
		sent = append(sent, bytes.Clone(b))
		return nil
	}
	ck(saveQuickAuto567(ctx, s, roles[0].ID, group13, send))
	ck(saveQuickAuto567(ctx, s, roles[0].ID, acct26, send))
	ck(saveQuickAuto567(ctx, s, roles[0].ID, empty26, send))
	ck(saveQuickAuto567(ctx, s, roles[0].ID, group12, send))
	if len(sent) != 2 || sent[0][2] != 13 || sent[0][3] != 1 || sent[1][2] != 12 || sent[1][3] != 1 {
		t.Fatal("native save response sequence")
	}
	if !bytes.Equal(sent[0][6:15], []byte{1, 0, 3, 0, 0, 0, 1, 1, 1}) {
		t.Fatal("raw group13 mode/selection values lost")
	}
	// A separate C2377 character-scope source option must not touch account or
	// other roster settings. The first account shares only scope1 group26.
	char26 := bytes.Clone(acct26)
	char26[1] = 0
	binary.LittleEndian.PutUint16(char26[10:], 0)
	ck(saveQuickAuto567(ctx, s, roles[0].ID, char26, send))
	ck(s.SaveCharacterSettingsCN(ctx, roles[0].ID, 5, map[uint16]uint16{149: 7}))
	// Exact sparse update changes only its one role-bound entry.
	other13 := bytes.Clone(group13)
	binary.LittleEndian.PutUint16(other13[10:], 2)
	ck(saveQuickAuto567(ctx, s, roles[1].ID, other13, send))
	ck(s.Close())
	s, e = characters.Open(path)
	ck(e)
	defer s.Close()
	for i, r := range roles {
		sent = nil
		ck(restoreQuickAuto567(ctx, s, r.ID, send))
		if len(sent) != 4 {
			t.Fatal("wrong restore packet count")
		}
		for j, p := range [][2]byte{{0, 12}, {0, 13}, {1, 26}, {0, 26}} {
			b := sent[j]
			if len(b) != 5122 || b[1] != p[0] || b[2] != p[1] {
				t.Fatal("wrong native scope")
			}
		}
		role12 := sent[0]
		role13 := sent[1]
		account := sent[2]
		personal := sent[3]
		if i == 0 {
			if role12[4] != 1 || binary.LittleEndian.Uint16(role12[6:]) != 2400 || binary.LittleEndian.Uint16(role12[24:]) != 1 || !bytes.Equal(role12[26:36], bytes.Repeat([]byte{1}, 10)) {
				t.Fatal("group12 raw snapshot")
			}
			if !bytes.Equal(role13[6:15], []byte{1, 0, 3, 0, 0, 0, 1, 1, 1}) || personal[4] != 1 || binary.LittleEndian.Uint16(personal[6:]) != 0 || personal[8] != 1 {
				t.Fatal("role1 state")
			}
		} else if i == 1 {
			if role12[4] != 0 || !bytes.Equal(role13[6:15], []byte{2, 0, 3, 0, 0, 0, 1, 1, 1}) || personal[4] != 0 {
				t.Fatal("role2 inherited other role")
			}
		} else if role12[4] != 0 || role13[4] != 0 || personal[4] != 0 {
			t.Fatal("other-account role settings leaked")
		}
		if i < 2 {
			if account[3] != 3 || account[4] != 1 || binary.LittleEndian.Uint16(account[6:]) != 1 || account[8] != 1 {
				t.Fatal("shared account source not restored")
			}
		} else if account[4] != 0 {
			t.Fatal("cross account source leak")
		}
	}
	groups, e := s.CharacterSettingsCN(ctx, roles[0].ID)
	ck(e)
	if groups[5][149] != 7 {
		t.Fatal("unrelated buff preference overwritten")
	}
	bad := bytes.Clone(group13)
	bad[1] = 1
	if _, _, _, e = gamewire.DecodeQuickAutoOptions567(bad); e == nil {
		t.Fatal("account role mode accepted")
	}
	bad = bytes.Clone(group13)
	binary.LittleEndian.PutUint16(bad[12:], 0)
	if e = saveQuickAuto567(ctx, s, roles[0].ID, bad, send); e == nil {
		t.Fatal("duplicate key accepted")
	}
	rows, ok, e := s.QuickAutoOptions567(ctx, roles[0].ID, 0, 13)
	ck(e)
	if !ok || rows[0] != 1 || rows[1] != 3 || rows[2] != 0 {
		t.Fatal("rejection modified setting")
	}
}
