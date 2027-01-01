package characters

import (
	"context"
	"testing"
)

func TestDungeonGuideSettingsStore(t *testing.T) {
	ctx := context.Background()
	s, role := adventureStore(t)
	entries := []DungeonSetting{{Key: 3, Value: 7}, {Key: 105, Value: 2}}
	ok, err := s.SaveDungeonSettings(ctx, role, entries)
	if err != nil || !ok {
		t.Fatalf("save = %v %v", ok, err)
	}
	got, err := s.ReadDungeonSettings(ctx, role)
	if err != nil || len(got) != 2 || got[0] != entries[0] || got[1] != entries[1] {
		t.Fatalf("read = %+v %v", got, err)
	}
	if ok, err = s.SaveDungeonSettings(ctx, role, []DungeonSetting{{Key: 175, Value: 1}}); err != nil || ok {
		t.Fatalf("out-of-range key accepted")
	}
	if ok, err = s.SetOculusGuideHidden(ctx, role, true); err != nil || !ok {
		t.Fatalf("oculus hide = %v %v", ok, err)
	}
	got, err = s.ReadDungeonSettings(ctx, role)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range got {
		if e.Key == 105 && e.Value == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("oculus bit not set: %+v", got)
	}
	if ok, err = s.SetOculusGuideHidden(ctx, role, false); err != nil || !ok {
		t.Fatalf("oculus show = %v %v", ok, err)
	}
	got, _ = s.ReadDungeonSettings(ctx, role)
	for _, e := range got {
		if e.Key == 105 && e.Value != 0 {
			t.Fatalf("oculus bit not cleared: %+v", got)
		}
	}
}

func TestCharacterOptionsStore(t *testing.T) {
	ctx := context.Background()
	s, role := adventureStore(t)
	ok, err := s.SaveCharacterOptions(ctx, role, 18, []DungeonSetting{{Key: 2, Value: 7}})
	if err != nil || !ok {
		t.Fatalf("save group 18 = %v %v", ok, err)
	}
	if ok, err = s.SaveCharacterOptions(ctx, role, 20, []DungeonSetting{{Key: 127, Value: 3}}); err != nil || !ok {
		t.Fatalf("save group 20 = %v %v", ok, err)
	}
	got, err := s.ReadCharacterOptions(ctx, role)
	if err != nil || len(got[18]) != 1 || got[18][0] != (DungeonSetting{2, 7}) || len(got[20]) != 1 || got[20][0] != (DungeonSetting{127, 3}) || len(got[19]) != 0 {
		t.Fatalf("read options = %+v %v", got, err)
	}
	if ok, _ = s.SaveCharacterOptions(ctx, role, 18, []DungeonSetting{{Key: 6, Value: 1}}); ok {
		t.Fatal("group 18 key 6 accepted")
	}
	if ok, _ = s.SaveCharacterOptions(ctx, role, 18, nil); ok {
		t.Fatal("empty group 18 accepted")
	}
	if ok, _ = s.SaveCharacterOptions(ctx, role, 17, []DungeonSetting{{Key: 0, Value: 1}}); ok {
		t.Fatal("unsupported group accepted")
	}
}
