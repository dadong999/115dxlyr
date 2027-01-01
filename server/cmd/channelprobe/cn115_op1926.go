package main

import (
	"context"
	"fmt"
)

func init() { registerCn115Proto(1926, dnlSellMaterial) }

// C1926: echo [window,slot,count] only for a committed sale.
func dnlSellMaterial(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 25 || len(env.plain) < 12 {
		return nil
	}
	operation := fmt.Sprintf("%s:%d", env.session, env.seq)
	result, err := env.store.SellDnlMaterialOnce(context.Background(), env.role.ID, operation, env.plain[:12], dnlSellPrice)
	ack := make([]byte, 13)
	if err != nil {
		env.log("dnl_sell_rejected", map[string]any{"error": err.Error()})
		return env.send(1, 1926, ack)
	}
	ack[0] = 1
	copy(ack[1:], env.plain[:12])
	if err = env.send(1, 1926, ack); err != nil {
		return err
	}
	if err = dnlSendSeal(env, result.Balance); err != nil {
		return err
	}
	env.log("dnl_sell_ok", map[string]any{"item": result.Item, "count": result.Count, "gain": result.Gain, "replayed": result.Replayed})
	return dnlSendBags(env)
}
