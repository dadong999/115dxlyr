package main

import (
	"fmt"
	"math"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// Older direct callers keep their existing bound. The current C160 path
// supplies a permit derived from the actual held item's PVF source.
func boosterBatchAllowed567(template, count uint32, permits []characters.BoosterBatch567) bool {
	if len(permits) == 0 {
		return count > 0 && count <= 100
	}
	return len(permits) == 1 && permits[0].ValidFor(template, count)
}
func boosterBatchPermit567(permits []characters.BoosterBatch567) *characters.BoosterBatch567 {
	if len(permits) != 1 {
		return nil
	}
	p := permits[0]
	return &p
}
func boosterBatchChunks567(count uint32, permits []characters.BoosterBatch567) []uint32 {
	if len(permits) == 1 {
		return permits[0].Chunks()
	}
	return []uint32{count}
}

// Native S160 result rows contain template/count, not the inventory address.
// Aggregate identical display items without altering their individually
// committed inventory records, random rolls or actual equipped attributes.
func aggregateBoosterDisplay567(granted []characters.BoosterGranted) ([]characters.BoosterGranted, error) {
	var out []characters.BoosterGranted
	byID := map[uint32]int{}
	for _, r := range granted {
		if r.Template == 0 || r.Count == 0 {
			return nil, fmt.Errorf("invalid booster reward display")
		}
		if i, ok := byID[r.Template]; ok {
			if out[i].Count > math.MaxUint32-r.Count {
				return nil, fmt.Errorf("booster reward display overflow")
			}
			out[i].Count += r.Count
		} else {
			byID[r.Template] = len(out)
			out = append(out, r)
		}
	}
	// Each row is 15 bytes; the native reply packet uses bounded length.
	if len(out) > 4000 {
		return nil, fmt.Errorf("booster result exceeds packet capacity")
	}
	return out, nil
}

func decodeBoosterWithPermit567(body []byte, permits []characters.BoosterBatch567) (uint16, uint32, error) {
	if len(permits) == 1 {
		return gamewire.DecodeWeightedBooster567(body)
	}
	return gamewire.DecodeWeightedBooster(body)
}
