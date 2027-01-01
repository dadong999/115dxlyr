package characters

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAutomaticStoryDigestNewRole567(t *testing.T) {
	s, e := Open(":memory:", Policy{InitialFatigue: 156})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ctx := t.Context()
	r, e := s.Create(ctx, "RecapTest", 0, make([]byte, 10))
	if e != nil {
		t.Fatal(e)
	}
	if n, e := s.StoryDigestForSelection(ctx, r.ID, false); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if n, e := s.StoryDigestForSelection(ctx, r.ID, true); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	if _, e = s.db.Exec("UPDATE characters SET level=10 WHERE id=?", r.ID); e != nil {
		t.Fatal(e)
	}
	if n, e := s.StoryDigestForSelection(ctx, r.ID, true); e != nil || n != 10 {
		t.Fatal(n, e)
	}
	if got, e := s.ReadSynopses(ctx, r.ID); e != nil || len(got) != 0 {
		t.Fatal(got, e)
	}
	if got, e := s.UIGuides(ctx, r.ID); e != nil || len(got) != 0 {
		t.Fatal(got, e)
	}
}
func TestAutomaticStoryDigestAllMigrated567(t *testing.T) {
	src := os.Getenv("DNF_TEST_DIGEST_SAVE")
	if src == "" {
		t.Skip("requires actual backup")
	}
	b, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	f := filepath.Join(t.TempDir(), "roles.sqlite")
	if e = os.WriteFile(f, b, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Open(f)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ctx := t.Context()
	if e = s.OpenSelectionState(ctx); e != nil {
		t.Fatal(e)
	}
	// Compare all actual data rows of the unrelated protected tables, not only
	// counts. Reading deterministic rowid order preserves content identity.
	tables := []string{"characters", "quests", "quest_receipts", "tutorial_progress", "tutorial_flags", "character_initial_state", "character_read_synopsis", "character_ui_guide", "items", "stackable_items"}
	snapshot := func() map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, name := range tables {
			rows, e := s.db.Query("SELECT * FROM " + name + " ORDER BY rowid")
			if e != nil {
				t.Fatal(e)
			}
			cols, e := rows.Columns()
			if e != nil {
				t.Fatal(e)
			}
			h := sha256.New()
			var n int
			for rows.Next() {
				vals := make([]any, len(cols))
				ptr := make([]any, len(cols))
				for i := range vals {
					ptr[i] = &vals[i]
				}
				if e = rows.Scan(ptr...); e != nil {
					t.Fatal(e)
				}
				fmt.Fprintf(h, "%#v\n", vals)
				n++
			}
			if e = rows.Err(); e != nil {
				t.Fatal(e)
			}
			rows.Close()
			out[name] = fmt.Sprintf("%d:%x", n, h.Sum(nil))
		}
		return out
	}
	before := snapshot()
	roles, e := s.List(ctx)
	if e != nil || len(roles) != 71 {
		t.Fatal(len(roles), e)
	}
	for i := 0; i < 2; i++ {
		for _, r := range roles {
			n, e := s.StoryDigestForSelection(ctx, r.ID, true)
			if e != nil || n < uint32(r.Level) {
				t.Fatalf("role %d level %d digest %d %v", r.ID, r.Level, n, e)
			}
		}
	}
	after := snapshot()
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("%s mutated", k)
		}
	}
	var n int
	if e = s.db.QueryRow("SELECT count(*) FROM character_story_digest d JOIN characters c ON d.character_id=c.id WHERE d.last_level>=c.level").Scan(&n); e != nil || n != 71 {
		t.Fatal(n, e)
	}
	t.Log("71 roles accepted at actual current level; repeat retains digest; all 10 unrelated tables byte-content unchanged")
}
