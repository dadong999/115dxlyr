package characters

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/catalog"
)

func TestCharacterPassNativeBind567(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "pass.db")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { s.Close() }()
	if e = s.OpenGameplay(ctx); e != nil {
		t.Fatal(e)
	}
	if e = s.OpenPass567(ctx); e != nil {
		t.Fatal(e)
	}
	create := func(name string, job, growth byte) Role {
		opts := make([]byte, 12)
		opts[4] = 255
		opts[6] = growth
		r, e := s.Create(ctx, name, job, opts)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	bad := create("Other", 0, 1)
	a := create("Breaker", 17, 1)
	b := create("BreakerB", 17, 1)
	d := create("InFighter", 14, 5)
	p := &PassPlan567{CharacterPass567: catalog.CharacterPass567{ID: 802, Job: 17, Growth: 1, MinLevel: 1}}
	q := &PassPlan567{CharacterPass567: catalog.CharacterPass567{ID: 2698, Job: 14, Growth: 5, MinLevel: 1}}
	if _, e = s.BindNativePassSlot567(ctx, p, bad.Slot); !errors.Is(e, ErrPassRole567) {
		t.Fatal(e)
	}
	if _, e = s.BindNativePassSlot567(ctx, p, d.Slot); !errors.Is(e, ErrPassRole567) {
		t.Fatal(e)
	}
	if _, e = s.BindNativePassSlot567(ctx, p, 9999); e == nil {
		t.Fatal("illegal slot accepted")
	}
	if ok, e := s.CharacterPassUnbound567(ctx, "local-stage1", 802); e != nil || !ok {
		t.Fatal(ok, e)
	}
	// A client request is a slot, not the actor ID. No premium, attendance,
	// progress or mail is awarded by this explicit designation.
	for i := 0; i < 2; i++ {
		st, e := s.BindNativePassSlot567(ctx, p, a.Slot)
		if e != nil || st != (PassState567{Role: a.ID}) {
			t.Fatal(st, e)
		}
	}
	if _, e = s.BindNativePassSlot567(ctx, p, b.Slot); !errors.Is(e, ErrPassBound567) {
		t.Fatalf("rebind %v", e)
	}
	if _, e = s.ApplyPass567(ctx, b.ID, p, PassAction567{At: time.Now(), Bind: true}); !errors.Is(e, ErrPassBound567) {
		t.Fatalf("chat rebind %v", e)
	}
	if e = s.Delete(ctx, a.Slot, a.Name); !errors.Is(e, ErrPassBound567) {
		t.Fatal("deleted designated role", e)
	}
	// Independently designate second activity without changing first.
	if st, e := s.BindNativePassSlot567(ctx, q, d.Slot); e != nil || st != (PassState567{Role: d.ID}) {
		t.Fatal(st, e)
	}
	if _, e = s.PendingCNMail(ctx, a.ID, true); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	st, slot, e := s.NativePassProfile567(ctx, p)
	if e != nil || st != (PassState567{Role: a.ID}) || slot != a.Slot {
		t.Fatal(st, slot, e)
	}
	st, slot, e = s.NativePassProfile567(ctx, q)
	if e != nil || st != (PassState567{Role: d.ID}) || slot != d.Slot {
		t.Fatal(st, slot, e)
	}
}
