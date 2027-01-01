package main

import (
	"context"
	"encoding/binary"

	"dnflocal/internal/characters"
)

func init() { registerCn115Proto(972, cn115GoldCarry) }

// cn115GoldCarry mirrors Cn110GoldCarry.HandleAsync. The frame is exactly 21
// bytes and the decrypted body exactly 8; the request tier is body[1] and must
// be 1..16. C# answers Result(success, savedTier) on C972, then the N938
// restore frame, and pushes the bags after a successful expansion.
func cn115GoldCarry(env compatOpEnv) error {
	if len(env.raw) != 21 || env.role == nil || env.store == nil {
		return nil
	}
	body := env.plain
	if len(body) != 8 || body[1] < 1 || body[1] > 16 {
		env.log("cn115_gold_carry_invalid", map[string]any{"bytes": len(body)})
		return nil
	}
	target := body[1]
	ctx := context.Background()

	// C# refuses the expansion outside town. The Go server has no quest
	// adventure state on this path, so only the town gate that exists here is
	// enforced: an active dungeon session blocks it.
	if !env.town() {
		env.log("cn115_gold_carry_not_in_town", map[string]any{"target": target})
		return nil
	}

	key := env.replayKey("gold-carry", body)
	if key == "" {
		env.log("cn115_gold_carry_replay_unavailable", nil)
		return nil
	}
	success := false
	if _, _, err := env.store.ExpandGoldCarry(ctx, env.roleID(), key, target); err == nil {
		success = true
	} else {
		env.log("cn115_gold_carry_rejected", map[string]any{"target": target, "error": err.Error()})
	}

	tier, err := env.store.GoldCarryTier(ctx, env.roleID())
	if err != nil {
		return nil
	}
	if err = env.send(1, 972, cn115GoldCarryResult(success, tier)); err != nil {
		return err
	}
	if err = cn115GoldCarryRestore(env, tier); err != nil {
		return err
	}
	if success {
		env.log("cn115_gold_carry", map[string]any{"target": target, "tier": tier})
		return cn115PushBags(env)
	}
	return nil
}

// cn115GoldCarryResult mirrors Cn110GoldCarry.Result. C# throws when the tier
// exceeds 16; the Go side clamps to the same failure shape instead, because a
// stored tier above 16 cannot exist.
func cn115GoldCarryResult(success bool, tier byte) []byte {
	body := make([]byte, 8)
	if success {
		body[0] = 1
		body[1] = tier
		return body
	}
	binary.LittleEndian.PutUint16(body[1:], 19)
	body[3] = tier
	binary.LittleEndian.PutUint32(body[4:], 2)
	return body
}

// cn115GoldCarryRestore mirrors Cn110GoldCarry.RestoreAsync: a 16-byte N938
// frame carrying the saved tier and the five configured presentation bytes.
func cn115GoldCarryRestore(env compatOpEnv, tier byte) error {
	body := make([]byte, 16)
	body[0] = tier
	copy(body[1:], characters.GoldCarryStateOpaque)
	return env.send(0, 938, body)
}
