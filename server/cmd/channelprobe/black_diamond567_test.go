package main

import (
	"dnflocal/internal/characters"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBlackDiamondN66Migrated567(t *testing.T) {
	src := os.Getenv("DNF_TEST_DIAMOND_SAVE")
	if src == "" {
		t.Skip("requires actual migrated fixture")
	}
	b, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "roles.sqlite")
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := characters.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.EnableBlackDiamond567()
	until, e := s.BlackDiamondUntil567(t.Context(), 1)
	if e != nil {
		t.Fatal(e)
	}
	n := 0
	e = sendShopContracts(s, 1, func(kind byte, op uint16, b []byte) error {
		if kind != 0 || op != 66 || len(b) != 16 || binary.LittleEndian.Uint16(b) != 2 || b[2] != 56 {
			t.Fatalf("unexpected N66 %x", b)
		}
		if int64(binary.LittleEndian.Uint64(b[3:])) > until-time.Now().Unix()+1 || int64(binary.LittleEndian.Uint64(b[3:])) < until-time.Now().Unix()-1 {
			t.Fatal("wrong deadline")
		}
		n++
		return nil
	})
	if e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
