package main

import (
	"context"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// The request names packs. Product.Count is the number of units per pack,
// except in the timed clothing/service families where it is an option ID.
// GoldPrice on these latter rows is the service term, not a second debit.
type shopQuote struct {
	packs, units, cera, gold uint32
}

func quoteShopProduct(p catalog.CeraShopProduct, packs uint32) (shopQuote, error) {
	var q shopQuote
	if packs == 0 || p.Count == 0 || p.ItemID == 0 {
		return q, fmt.Errorf("invalid shop quantity")
	}
	units := p.Count
	if !p.Stackable || p.Section == "[selectable character premium]" {
		if packs != 1 {
			return q, fmt.Errorf("invalid shop quantity")
		}
		units = 1
	}
	q.packs = packs
	unitGold := uint32(0)
	if p.CeraPrice == 0 {
		if !p.Stackable || p.GoldPrice == 0 || p.Section == "[selectable character premium]" {
			return q, fmt.Errorf("unavailable shop currency")
		}
		unitGold = p.GoldPrice
	}
	if uint64(max(units, unitGold, p.CeraPrice))*uint64(packs) > math.MaxInt32 {
		return q, fmt.Errorf("invalid shop quantity")
	}
	q.units, q.cera, q.gold = units*packs, p.CeraPrice*packs, unitGold*packs
	if p.Stackable && p.StackLimit != 0 && q.units > p.StackLimit {
		return shopQuote{}, fmt.Errorf("shop stack limit")
	}
	return q, nil
}

func shopRefusal(err error, missing uint32, q shopQuote) string {
	switch {
	case errors.Is(err, characters.ErrPassRole567):
		return err.Error()
	case errors.Is(err, characters.ErrSeasonQuota567):
		return "该账号已达本期购买上限，未扣费。"
	case errors.Is(err, catalog.ErrUnsupportedMedicine):
		return "当前版本暂不支持该道具的使用效果，购买已取消，未扣费。"
	case errors.Is(err, characters.ErrInventoryExpansion):
		return err.Error()
	case missing != 0:
		return fmt.Sprintf("商城缺少商品 %d 的资料，未扣费。", missing)
	case strings.Contains(err.Error(), "insufficient gold"):
		return fmt.Sprintf("购买需要 %d 金币，余额不足，未扣费。", q.gold)
	case strings.Contains(err.Error(), "cera insufficient"):
		return fmt.Sprintf("购买需要 %d 点券，余额不足，未扣费。", q.cera)
	case strings.Contains(err.Error(), "inventory is full"), strings.Contains(err.Error(), "bag full"):
		return "对应物品栏空间不足，请整理后再购买。未扣费。"
	case strings.Contains(err.Error(), "stack limit"), strings.Contains(err.Error(), "stack quantity"):
		return "超过道具堆叠上限，请分次购买。未扣费。"
	case strings.Contains(err.Error(), "single-row"), strings.Contains(err.Error(), "shop quantity"):
		return "请单独选择一种商品，并检查购买数量。未扣费。"
	case strings.Contains(err.Error(), "shop currency"), strings.Contains(err.Error(), "payment mode"):
		return "当前商品不支持这种支付方式，未扣费。"
	default:
		return "商城暂时无法完成这笔购买，未扣费。"
	}
}

// These are transformation, account and activity actions. A plain CMD44
// has no choice of target and must never destroy them as a healing potion.
func specialShopAction(id uint32) bool {
	switch id {
	case 2683829, 490716415, 490720182, 490720305, 490719450, 490719451:
		return true
	}
	return false
}

func shopContractBody(c characters.ActiveShopContract) []byte {
	b := make([]byte, 16)
	binary.LittleEndian.PutUint16(b, 2)
	b[2] = c.Type
	binary.LittleEndian.PutUint64(b[3:], uint64(c.Remaining))
	return b
}

func sendShopContracts(store *characters.Store, role int64, send func(byte, uint16, []byte) error) error {
	rows, err := store.ShopContracts(context.Background(), role)
	if err != nil {
		return err
	}
	until, err := store.BlackDiamondUntil567(context.Background(), role)
	if err != nil {
		return err
	}
	if remaining := until - time.Now().Unix(); remaining > 0 {
		rows = append(rows, characters.ActiveShopContract{Type: characters.BlackDiamondPremium567, Remaining: remaining})
	}
	for _, r := range rows {
		if err := send(0, 66, shopContractBody(r)); err != nil {
			return err
		}
	}
	return nil
}

func grantedContract(store *characters.Store, grants []characters.BoosterGranted) bool {
	for _, g := range grants {
		if store.IsShopContract(g.Template) {
			return true
		}
	}
	return false
}
