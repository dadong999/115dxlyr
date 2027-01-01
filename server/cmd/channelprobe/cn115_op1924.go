package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1924, dnlCraft) }

// C1924: u32 recipeNo + u32 count. Replays reuse the original lucky bonus.
func dnlCraft(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 21 || len(env.plain) < 8 {
		return nil
	}
	recipeNo := binary.LittleEndian.Uint32(env.plain)
	count := binary.LittleEndian.Uint32(env.plain[4:])
	operation := fmt.Sprintf("%s:%d", env.session, env.seq)
	bonus, replayed, err := env.store.CraftDnlOnce(context.Background(), env.role.ID, operation, recipeNo, count, rand.Intn(100) < dnlLuckyChancePercent, env.itemInfo)
	if err != nil {
		env.log("dnl_craft_failed", map[string]any{"recipe": recipeNo, "count": count, "error": err.Error()})
		if errors.Is(err, characters.ErrDisjointBagFull) {
			if b, e := gamewire.OrderNotice("家园材料袋或物品栏空间不足，制作材料未扣除。"); e == nil {
				if e = env.send(0, 488, b); e != nil {
					return e
				}
			}
		}
		if err = dnlCraftAck(env, 0, recipeNo, 0); err != nil {
			return err
		}
		return dnlSendMaterialBag(env)
	}
	if err = dnlSendMaterialBag(env); err != nil {
		return err
	}
	if err = dnlSendBags(env); err != nil {
		return err
	}
	env.log("dnl_craft_ok", map[string]any{"recipe": recipeNo, "count": count, "bonus": bonus, "replayed": replayed})
	return dnlCraftAck(env, 1, recipeNo, bonus)
}
