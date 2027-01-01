package main

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

func TestCharacterPassLegacyMissingRoleDoesNotStopRoster567(t *testing.T) {
	ctx := t.Context()
	ck := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "profile.db")
	s, err := characters.Open(path)
	ck(err)

	ck(s.OpenGameplay(ctx))
	ck(s.OpenPass567(ctx))
	role, err := s.Create(ctx, "Prior", 0, make([]byte, 12))
	ck(err)
	ck(s.Close())
	db, err := sql.Open("sqlite", path)
	ck(err)
	defer func() { db.Close() }()
	const state = "{\"Role\":1,\"Exp\":500,\"Premium\":true}"
	if role.ID != 1 {
		t.Fatal(role.ID)
	}
	_, err = db.Exec("INSERT INTO pass_567 VALUES('local-stage1',802,?)", state)
	ck(err)
	plans := map[uint32]*characters.PassPlan567{802: {CharacterPass567: catalog.CharacterPass567{ID: 802, Job: 17, Growth: 1, MinLevel: 1}}, 2698: {CharacterPass567: catalog.CharacterPass567{ID: 2698}}}
	for _, account := range []string{"deleted:1", "local-stage1"} {
		_, err = db.Exec("UPDATE characters SET account=? WHERE id=?", account, role.ID)
		ck(err)
		ck(db.Close())
		s, err = characters.Open(path)
		ck(err)
		defer s.Close()
		var refused, sent int
		log := func(m map[string]any) {
			if m["kind"] == "character_pass_profile_refused" && m["event"] == uint32(802) {
				refused++
			}
		}
		send := func(byte, uint16, []byte) error { sent++; return nil }
		ck(syncUnboundCharacterPass567(s, plans, send, log))
		if sent != 1 || refused != 1 {
			t.Fatalf("expected one healthy pass and one logged rejection: sent=%d, refused=%d", sent, refused)
		}
		failure := errors.New("write failed")
		if err = syncUnboundCharacterPass567(s, plans, func(byte, uint16, []byte) error { return failure }, nil); !errors.Is(err, failure) {
			t.Fatalf("lost transport error: %v", err)
		}
		ck(s.Close())
		db, err = sql.Open("sqlite", path)
		ck(err)
		var actual string
		ck(db.QueryRow("SELECT state FROM pass_567 WHERE event=802").Scan(&actual))
		if actual != state {
			t.Fatal("stale profile lost saved state")
		}
	}
}
