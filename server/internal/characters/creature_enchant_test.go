package characters

import (
	"encoding/binary"
	"testing"
)

func TestCreatureEnchantSlotAndPersistence(t *testing.T) {
	ctx := t.Context()
	s, r, path := creatureFixture(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(grantPetSample(ctx, s, r.ID, 400991307, "pet"))
	_, err := s.db.Exec("INSERT INTO stackable_items(character_id,slot,template,quantity) VALUES(?,117,490718491,2)", r.ID)
	check(err)
	// Replay a 56.7.15 C272 from consumable slot 117 to pet bag 7/0.
	wire := [16]byte{0, 117, 0, 7}
	apply := func(key string, result EnchantResult) (bool, error) {
		_, replay, err := s.EnchantEquipment(ctx, r.ID, key, wire[:], 117, 7, 0, func(bead, target uint32, tier byte) (EnchantResult, error) {
			if bead != 490718491 || target != 400991307 || tier != 0 {
				t.Fatal("unexpected target", bead, target, tier)
			}
			return result, nil
		})
		return replay, err
	}
	for _, invalid := range []EnchantResult{{Pool: 30007, Index: 9}, {Card: 490718647, Title: true}} {
		if _, err = apply("first", invalid); err == nil {
			t.Fatal("accepted a title enchant on a pet")
		}
	}
	if !enchantTargetSlot(7, 319) || !enchantTargetSlot(3, 26) || enchantTargetSlot(3, 33) || enchantTargetSlot(3, 27) || enchantTargetSlot(7, 320) {
		t.Fatal("invalid creature enchant address range")
	}
	card := EnchantResult{Card: 490718647}
	again, err := apply("first", card)
	check(err)
	if again {
		t.Fatal("first use treated as replay")
	}
	check(s.Close())
	s, err = Open(path)
	check(err)
	defer s.Close()
	check(s.OpenGameplay(ctx))
	again, err = apply("first", EnchantResult{})
	check(err)
	if !again {
		t.Fatal("receipt lost on reopen")
	}
	list, err := s.Items(ctx, r.ID)
	check(err)
	if len(list) != 2 || list[0].Quantity != 1 || list[1].Creature == nil || len(list[1].State) != 212 ||
		binary.LittleEndian.Uint32(list[1].State[6:]) != 0 || binary.LittleEndian.Uint32(list[1].State[14:]) != card.Card {
		t.Fatal("lost pet or duplicate charge", list)
	}
	_, err = s.db.Exec("DELETE FROM item_creature WHERE item_id=?", list[1].ID)
	check(err)
	if _, err = apply("orphan", card); err == nil {
		t.Fatal("orphaned pet accepted")
	}
	list, err = s.Items(ctx, r.ID)
	check(err)
	if len(list) != 2 || list[0].Quantity != 1 {
		t.Fatal("charged for missing pet")
	}
}
