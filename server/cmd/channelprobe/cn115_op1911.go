package main

import (
	"context"
	"encoding/binary"
)

func init() { registerCn115Proto(1911, dnlBagOrder) }

// dnlBagOrder mirrors Cn115DnlBagOrderHandler (C1911):u8 src + u32 itemId + u8 dst。
// 无应答;顺序变化后保存并重推 CN2086 材料袋。
func dnlBagOrder(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 25 || len(env.plain) < 6 {
		return nil
	}
	src := env.plain[0]
	itemID := binary.LittleEndian.Uint32(env.plain[1:5])
	dst := env.plain[5]
	ctx := context.Background()
	list, err := env.store.DnlMaterialBagOrdered(ctx, env.role.ID)
	if err != nil {
		env.log("dnl_bag_order_error", map[string]any{"error": err.Error()})
		return nil
	}
	if int(src) < len(list) && list[src].ItemID == itemID && int(dst) < len(list) && src != dst {
		order := make([]uint32, 0, len(list))
		for _, it := range list {
			order = append(order, it.ItemID)
		}
		moving := order[src]
		order = append(order[:src], order[src+1:]...)
		order = append(order[:dst], append([]uint32{moving}, order[dst:]...)...)
		if err = env.store.DnlMaterialBagSaveOrder(ctx, env.role.ID, order); err != nil {
			env.log("dnl_bag_order_save_error", map[string]any{"error": err.Error()})
			return nil
		}
		env.log("dnl_bag_reordered", map[string]any{"src": src, "dst": dst, "item": itemID})
		return dnlSendMaterialBag(env)
	}
	env.log("dnl_bag_order_noop", map[string]any{"src": src, "dst": dst, "item": itemID, "count": len(list)})
	return nil
}
