package gamewire

import (
	"bytes"
	"dnflocal/internal/characters"
	"testing"
)

func TestBlackDiamondActor567(t *testing.T) {
	pet := ordinaryPetForWire(26, 81)
	pet.Space = 3
	pet.Creature.Name = "Pet"
	for _, items := range [][]characters.Item{nil, {pet, {Space: 3, Slot: 12, Template: 401040095}}} {
		b, e := UserInfoBasic565WithEquipment(3, "Test", 0, 0x31, 115, items)
		if e != nil {
			t.Fatal(e)
		}
		b, e = ActorBasic567(b)
		if e != nil {
			t.Fatal(e)
		}
		at, e := GuildActorSuffix567(b, 3)
		if e != nil {
			t.Fatal(e)
		}
		nameAt, _, e := guildIdentityOffsets(b[at:])
		if e != nil {
			t.Fatal(e)
		}
		a, e := WithBlackDiamondActor567(b, 3, true)
		if e != nil {
			t.Fatal(e)
		}
		if a[at+nameAt-5] != 1 {
			t.Fatal("missing flag")
		}
		back, e := WithBlackDiamondActor567(a, 3, false)
		if e != nil || !bytes.Equal(back, b) {
			t.Fatalf("other fields mutated %v", e)
		}
	}
}
