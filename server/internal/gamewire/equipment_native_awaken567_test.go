package gamewire

import (
	"bytes"
	"testing"
)

func TestEquipmentDetail567NativeWornAwakeningProjection(t *testing.T) {
	for _, item := range []struct {
		slot     uint16
		template uint32
	}{
		{12, 101040834}, {14, 100051404}, {19, 100301847},
		{22, 100345985}, {38, 100401606}, {39, 100401606},
		{40, 100401606}, {41, 100401606}, {42, 100401606}, {43, 100401606},
		{44, 100401606}, {45, 100401606}, {46, 100401606}, {47, 100401606}, {48, 100401606},
	} {
		plain := EquipmentRecord(item.slot, item.template, 0)
		base, err := EquipmentDetailSection([]SpaceRow{{Record: plain}})
		if err != nil {
			t.Fatal(err)
		}
		tail := len(base) - 14 - 85
		for level := byte(1); level <= 3; level++ {
			record := plain
			record[197] = level
			rows := []SpaceRow{{Record: record, NativeAwakeningAllowed: true}}
			got, err := EquipmentDetailSection(rows)
			if err != nil {
				t.Fatalf("slot %d level %d: %v", item.slot, level, err)
			}
			want := bytes.Clone(base)
			want[tail+67] = level
			if !bytes.Equal(want, got) || rows[0].Record != record ||
				!bytes.Contains(SpaceItemUpdate(3, rows), record[:]) || rows[0].LegacyImported {
				t.Fatalf("native awakening not lossless in slot %d", item.slot)
			}
		}
	}
}

func TestEquipmentDetail567NativeAwakeningRejectsIneligibleAndUnknown(t *testing.T) {
	for _, tt := range []struct {
		name      string
		slot      uint16
		template  uint32
		level     byte
		qualified bool
		avatar    bool
		extra     bool
	}{
		{"unknown level", 38, 100401606, 4, true, false, false},
		{"unknown template", 38, 123456789, 3, true, false, false},
		{"primeval", 46, 100401607, 3, true, false, false},
		{"unqualified record", 38, 100401606, 3, false, false, false},
		{"wrong slot", 49, 100401606, 3, true, false, false},
		{"avatar", 38, 100401606, 3, true, true, false},
		{"unknown unrelated field", 38, 100401606, 3, true, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := EquipmentRecord(tt.slot, tt.template, 0)
			raw[197] = tt.level
			if tt.extra {
				raw[13] = 1
			}
			if _, err := EquipmentDetailSection([]SpaceRow{{Record: raw, NativeAwakeningAllowed: tt.qualified, TableTypeAtMostEleven: tt.avatar}}); err == nil {
				t.Fatal("accepted invalid adjustment state")
			}
		})
	}
}
