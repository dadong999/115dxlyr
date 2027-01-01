package characters

import (
	"path/filepath"
	"testing"
)

func TestCharacterPassUnbound567PersistedProtection(t *testing.T) {
	ctx := t.Context()
	s, err := Open(filepath.Join(t.TempDir(), "pass.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(event uint32, want bool) {
		t.Helper()
		got, err := s.CharacterPassUnbound567(ctx, "local-stage1", event)
		if err != nil || got != want {
			t.Fatalf("event %d got %t err %v want %t", event, got, err, want)
		}
	}
	check(802, true)
	check(2698, true)
	must(s.OpenGameplay(ctx))
	must(s.OpenPass567(ctx))
	check(802, true)
	check(2698, true)
	var n int
	must(s.db.QueryRow("SELECT count(*) FROM pass_567").Scan(&n))
	if n != 0 {
		t.Fatal("projection created pass state")
	}
	_, err = s.db.Exec("INSERT INTO pass_567 VALUES('local-stage1',802,'{}'),('another',2698,?)", `{"Role":77}`)
	must(err)
	check(802, true)
	check(2698, true)
	_, err = s.db.Exec("UPDATE pass_567 SET state=? WHERE account='local-stage1' AND event=802", `{"Role":69,"Premium":true,"Exp":500}`)
	must(err)
	check(802, false)
	check(2698, true)
	_, err = s.db.Exec("INSERT INTO pass_actions_567 VALUES('local-stage1',2698,71,'paid')")
	must(err)
	check(2698, false)
	_, err = s.db.Exec("UPDATE pass_567 SET state='invalid' WHERE account='local-stage1' AND event=802")
	must(err)
	if got, err := s.CharacterPassUnbound567(ctx, "local-stage1", 802); err == nil || got {
		t.Fatal("malformed data overwritten")
	}
}
