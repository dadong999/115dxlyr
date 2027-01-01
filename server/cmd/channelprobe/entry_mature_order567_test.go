package main

import (
	"bytes"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMatureSelectionOrder567(t *testing.T) {
	raw, e := withSelectionStateSnapshots([]entryPacket{
		{"selection", 1, 4, []byte{1}},
		{"actor_basic", 0, 2, []byte{0}},
		{"actor_detail", 0, 2, []byte{1}},
		{"world_initialization_complete", 0, 124, nil},
	}, 115, []int32{2, 13}, []byte{16, 65})
	if e != nil {
		t.Fatal(e)
	}
	plan, read, e := deferSelectionReadState567(raw)
	if e != nil || len(read) != 2 || read[0].ID != 2310 || read[1].ID != 426 || !bytes.Equal(read[1].Body, []byte{2, 16, 65, 0, 0, 0, 0, 0}) {
		t.Fatal("saved reads altered", read, e)
	}
	state := make([]byte, 212)
	binary.LittleEndian.PutUint16(state, 9) // authoritative worn address has changed
	binary.LittleEndian.PutUint32(state[2:6], 101001156)
	state[10] = 15
	items := []characters.Item{{Space: 3, Slot: 12, Template: 101001156, State: state}, {Space: 0, Slot: 9, Template: 101010975}}
	bags := matureSelectionBags567(items, 100)
	if len(bags) != 2 || bags[0].ID != 13 || bags[1].ID != 13 || bags[0].Body[0] != 0 || bags[1].Body[0] != 1 {
		t.Fatal("bags malformed")
	}
	var ids []uint16
	for _, p := range plan {
		if p.Name == "actor_basic" {
			for _, b := range bags {
				ids = append(ids, b.ID)
			}
			ids = append(ids, 2610, read[0].ID, read[1].ID)
		}
		ids = append(ids, p.ID)
		if p.Name == "actor_detail" {
			weapon, ok := matureSelectionWeapon567(items)
			if !ok || weapon.ID != 14 || weapon.Body[0] != 3 || binary.LittleEndian.Uint16(weapon.Body[1:3]) != 1 || binary.LittleEndian.Uint16(weapon.Body[3:5]) != 12 || binary.LittleEndian.Uint32(weapon.Body[5:9]) != 101001156 || weapon.Body[13] != 15 {
				t.Fatal("actual weapon row altered", weapon.Body)
			}
			ids = append(ids, weapon.ID)
		}
	}
	want := []uint16{4, 1370, 13, 13, 2610, 2310, 426, 2, 2, 14, 124}
	if len(ids) != len(want) {
		t.Fatal(ids)
	}
	for i, v := range want {
		if ids[i] != v {
			t.Fatal(ids, want)
		}
	}
	if _, ok := matureSelectionWeapon567([]characters.Item{{Space: 1, Slot: 12, Template: 101001156}, {Space: 3, Slot: 10, Template: 401500535}}); ok {
		t.Fatal("synthetic real weapon created")
	}
}

func TestMatureSelectionHold567(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 24, 32, 0, time.UTC)
	if got := matureSelectionHold567(now.Add(-16*time.Millisecond), now, matureSelectionActorRegistration567); got != 284*time.Millisecond {
		t.Fatal(got)
	}
	if got := matureSelectionHold567(now.Add(-360*time.Millisecond), now, matureSelectionActorRegistration567); got != 0 {
		t.Fatal(got)
	}
	if got := matureSelectionHold567(time.Time{}, now, matureSelectionWeaponRegistration567); got != 0 {
		t.Fatal("unarmed selection delayed", got)
	}
	if got := matureSelectionHold567(now.Add(-16*time.Millisecond), now, matureSelectionWeaponRegistration567); got != 84*time.Millisecond {
		t.Fatal(got)
	}
}

func TestMatureSelectionSupplementalInventory567(t *testing.T) {
	odd, err := oddInventoryPacket567([]characters.Item{{Space: 47, Slot: 200, Template: 400410181}})
	if err != nil {
		t.Fatal(err)
	}
	p := []entryPacket{
		{"selection", 1, 4, []byte{1}},
		{"actor_basic", 0, 2, []byte{0}},
		{"personal_vault_initialized", 0, 13, gamewire.VaultListCN(characters.VaultPage{Space: characters.VaultSpace, Capacity: 8})},
		{"second_vault_initialized", 0, 13, gamewire.VaultListCN(characters.VaultPage{Space: characters.SecondVaultSpace, Capacity: 24})},
		odd,
		{"initial_skills", 0, 19, []byte{7}},
		{"actor_detail", 0, 2, []byte{1}},
		{"another_inventory", 0, 13, []byte{0, 0, 0, 0, 0}},
		{"world_initialization_complete", 0, 124, nil},
	}
	rest, before, err := deferSelectionSupplementalInventory567(p)
	if err != nil || len(before) != 3 || len(rest) != 6 {
		t.Fatal(rest, before, err)
	}
	for i := 0; i < 3; i++ {
		if before[i].Name != p[i+2].Name || !bytes.Equal(before[i].Body, p[i+2].Body) {
			t.Fatal("changed real bag", before[i])
		}
	}
	if rest[1].Name != "actor_basic" || rest[2].Name != "initial_skills" || rest[3].Name != "actor_detail" || rest[4].Name != "another_inventory" {
		t.Fatal(rest)
	}
	wrong := append([]entryPacket(nil), p...)
	wrong[3].Body = []byte{48, 24, 0, 0, 0}
	if _, _, err = deferSelectionSupplementalInventory567(wrong); err == nil {
		t.Fatal("invalid space accepted")
	}
}

func TestMatureSelectionEmptyOddInventory567(t *testing.T) {
	empty, err := oddInventoryPacket567(nil)
	if err != nil {
		t.Fatal(err)
	}
	plan := []entryPacket{{"actor_basic", 0, 2, nil}, empty, {"actor_detail", 0, 2, nil}}
	rest, before, err := deferSelectionSupplementalInventory567(plan)
	if err != nil || len(rest) != 2 || len(before) != 1 || !bytes.Equal(before[0].Body, []byte{47, 0, 0}) {
		t.Fatalf("empty space 47 lost on selection: %v %v %v", rest, before, err)
	}
	for _, body := range [][]byte{nil, {47}, {47, 0}, {47, 1, 0}, {47, 1, 0, 0, 0}, {47, 0, 0, 0}, {49, 0, 0}} {
		plan[1].Body = body
		if _, _, err := deferSelectionSupplementalInventory567(plan); err == nil {
			t.Fatalf("malformed odd snapshot accepted: %x", body)
		}
	}
	for _, bad := range [][]entryPacket{
		{empty, empty},
		{{empty.Name, 1, 13, empty.Body}},
		{{empty.Name, 0, 14, empty.Body}},
		{{"personal_vault_initialized", 0, 13, []byte{2, 0, 0}}},
		{{"second_vault_initialized", 0, 13, []byte{49, 0, 0}}},
	} {
		if _, _, err := deferSelectionSupplementalInventory567(bad); err == nil {
			t.Fatalf("invalid supplemental inventory accepted: %v", bad)
		}
	}
}

// Empty native space47 is the normal case for characters with no jade.
func TestMatureSelectionNativeOddSnapshots567(t *testing.T) {
	for _, items := range [][]characters.Item{nil, {{Space: 47, Slot: 1, Template: 400410181}}} {
		odd, e := oddInventoryPacket567(items)
		if e != nil {
			t.Fatal(e)
		}
		plan := []entryPacket{{"selection", 1, 4, []byte{1}}, {"actor_basic", 0, 2, []byte{0}}, odd, {"actor_detail", 0, 2, []byte{1}}}
		rest, before, e := deferSelectionSupplementalInventory567(plan)
		if e != nil || len(rest) != 3 || len(before) != 1 || !bytes.Equal(before[0].Body, odd.Body) {
			t.Fatalf("native jade selection: %v", e)
		}
		if len(items) == 0 && len(odd.Body) != 3 {
			t.Fatalf("unexpected empty size %d", len(odd.Body))
		}
		wrong := append([]entryPacket(nil), plan...)
		wrong[2].Body = append(append([]byte(nil), odd.Body...), 0)
		if _, _, e = deferSelectionSupplementalInventory567(wrong); e == nil {
			t.Fatal("malformed odd list accepted")
		}
	}
}

func TestMatureSelectionAllMigratedOddInventories567(t *testing.T) {
	src := os.Getenv("DNF_TEST_DIAMOND_SAVE")
	if src == "" {
		t.Skip("requires migrated snapshot")
	}
	b, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	f := filepath.Join(t.TempDir(), "roles.sqlite")
	if e = os.WriteFile(f, b, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := characters.Open(f)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	roles, e := s.List(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	var empty, nonempty, eligible int
	for _, r := range roles {
		items, e := s.Items(t.Context(), r.ID)
		if e != nil {
			t.Fatal(e)
		}
		odd, e := oddInventoryPacket567(items)
		if e != nil {
			t.Fatalf("role %d: %v", r.ID, e)
		}
		if len(odd.Body) == 3 {
			empty++
		} else {
			nonempty++
		}
		if r.Profession == 17 && r.Growth == 1 {
			eligible++
			if len(odd.Body) != 3 {
				t.Fatal("captured role no longer has empty odd inventory")
			}
		}
		_, before, e := deferSelectionSupplementalInventory567([]entryPacket{{"selection", 1, 4, []byte{1}}, {"actor_basic", 0, 2, []byte{0}}, odd, {"actor_detail", 0, 2, []byte{1}}})
		if e != nil || len(before) != 1 {
			t.Fatalf("role %d: %v", r.ID, e)
		}
	}
	if len(roles) != 71 || empty != 68 || nonempty != 3 || eligible != 1 {
		t.Fatalf("roles=%d empty=%d nonempty=%d breaker=%d", len(roles), empty, nonempty, eligible)
	}
	t.Logf("%d actual role odd snapshots accepted, %d empty including Breaker, %d nonempty", len(roles), empty, nonempty)
}
