package main

import (
	"context"
	"encoding/binary"

	"dnflocal/internal/characters"
)

func init() { registerCn115Proto(1926, dnlSellMaterial) }

// dnlSellMaterial mirrors Cn115DnlSellMaterialHandler (C1926):
// u32 winField + u32 slot + u32 count。
//
// 从普通背包(space=0)的指定槽位卖出家园材料(10332000..10334000):扣 count 个,
// 按单价加生活印章。成功 ACK 13 字节 = [1] + 原 12B 回显,随后推 CN2078 与背包快照;
// 失败 ACK 13 字节全零。
func dnlSellMaterial(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 25 || len(env.plain) < 12 {
		return nil
	}
	winField := binary.LittleEndian.Uint32(env.plain[0:4])
	slot := binary.LittleEndian.Uint32(env.plain[4:8])
	count := binary.LittleEndian.Uint32(env.plain[8:12])
	ctx := context.Background()
	ack := make([]byte, 13)
	var gainSeal uint32
	var soldCount uint32
	soldItem := uint32(0)

	if count > 0 && count <= 99999 {
		items, err := env.store.Items(ctx, env.role.ID)
		if err == nil {
			var source *characters.Item
			for i := range items {
				it := items[i]
				if it.Space == 0 && uint32(it.Slot) == slot && it.Template >= 10332000 && it.Template <= 10334000 && it.Quantity > 0 {
					source = &items[i]
					break
				}
			}
			if source != nil {
				sellN := source.Quantity
				if count < sellN {
					sellN = count
				}
				if sellN > 0 {
					if _, err = env.store.ConsumeStackableCount(ctx, env.role.ID, source.Slot, source.Template, sellN); err == nil {
						soldItem = source.Template
						soldCount = sellN
						gainSeal = dnlSellPrice(soldItem) * sellN
						if balance, berr := env.store.DnlSealBalance(ctx, env.role.ID); berr == nil {
							balance += gainSeal
							if serr := env.store.DnlSetSealBalance(ctx, env.role.ID, balance); serr == nil {
								_ = dnlSendSeal(env, balance)
							}
						}
					}
				}
			}
		}
	}

	if soldCount > 0 {
		ack[0] = 1
		copy(ack[1:13], env.plain[0:12])
	}
	if err := env.send(1, 1926, ack); err != nil {
		return err
	}
	if soldCount > 0 {
		env.log("dnl_sell_ok", map[string]any{
			"win": winField, "slot": slot, "item": soldItem, "count": soldCount,
			"gain": gainSeal, "req": count,
		})
		_ = dnlSendBags(env)
		return nil
	}
	env.log("dnl_sell_rejected", map[string]any{"win": winField, "slot": slot, "req": count})
	return nil
}
