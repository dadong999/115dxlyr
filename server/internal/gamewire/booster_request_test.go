package gamewire

import (
	"encoding/hex"
	"testing"
)

func TestCapturedSingleAndTenBoxRequests(t *testing.T) {
	for raw, want := range map[string]uint32{"4800010000000000": 1, "48000a0000000000": 10} {
		p, _ := hex.DecodeString(raw)
		slot, n, e := DecodeWeightedBooster(p)
		if e != nil || slot != 72 || n != want {
			t.Fatal(slot, n, e)
		}
	}
	for _, raw := range []string{"", "4800", "4800000000000000", "4800010000000100", "4800650000000000"} {
		p, _ := hex.DecodeString(raw)
		if _, _, e := DecodeWeightedBooster(p); e == nil {
			t.Fatal("malformed accepted", raw)
		}
	}
}

func TestWeightedBoosterNative675567(t *testing.T) {
	p, _ := hex.DecodeString("5f00a30200000000")
	slot, n, e := DecodeWeightedBooster567(p)
	if e != nil || slot != 95 || n != 675 {
		t.Fatal(slot, n, e)
	}
	for _, raw := range []string{"5f00000000000000", "5f00112700000000", "5f00a30200000100", "5f00"} {
		p, _ := hex.DecodeString(raw)
		if _, _, e := DecodeWeightedBooster567(p); e == nil {
			t.Fatal(raw)
		}
	}
}
