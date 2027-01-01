package gamewire

import (
	"dnflocal/internal/characters"
	"encoding/binary"
)

// Current 56.7.15 N2836 (1450f1030) reads 13 key/count qwords (104B).
// Getter 1450f6860 scans all 13 exact IDs; common shards have their own pair.
func StarShardSnapshot567(counts [12]uint32, common uint32) []byte {
	b := make([]byte, 104)
	for i, n := range counts {
		binary.LittleEndian.PutUint32(b[i*8:], characters.FirstStarShard567+uint32(i))
		binary.LittleEndian.PutUint32(b[i*8+4:], n)
	}
	binary.LittleEndian.PutUint32(b[96:], characters.CommonStarShard567)
	binary.LittleEndian.PutUint32(b[100:], common)
	return b
}
