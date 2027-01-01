package main

import (
	"context"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func isAbyssScaleShopQuery(id uint32) bool {
	// 56.7.15 queries the NPC on entering ItemShop/100001774_Enchant_Book.shp.
	return id == 100001774 || id == 100000694 || id == characters.AbyssScaleBox
}

func sendAbyssScaleCounts(store *characters.Store, role int64, query bool, send func(byte, uint16, []byte) error, event func(map[string]any)) bool {
	n, err := store.AbyssScaleBought(context.Background(), role)
	if err != nil {
		event(map[string]any{"kind": "abyss_scale_count_error", "role": role, "error": err.Error()})
		return !query || send(1, 707, characters.Refusal()) == nil
	}
	// Include an explicit zero so switching characters clears the previous count.
	group := gamewire.ShopPurchaseGroup{Kind: 0, Slotted: []gamewire.ShopPurchaseRecord{{ItemID: characters.AbyssScaleBox, SlotValue: n}}}
	p := gamewire.ShopPurchaseCounts([]gamewire.ShopPurchaseGroup{group})
	event(map[string]any{"kind": "abyss_scale_counts", "role": role, "bought": n, "query": query})
	if query {
		return send(1, 707, p) == nil
	}
	return send(0, 1569, p[1:]) == nil
}
