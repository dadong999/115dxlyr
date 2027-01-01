package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"
)

func init() { registerCn115Proto(1922, dnlBuildAction) }

// dnlBuildAction mirrors Cn115DnlBuildActionHandler (C1922):
// u32 op + u8 cat + 10×u32 fields(op=1 cat=2 放置/记录,op=2 cat=1 切主题,
// op=2 cat=2 移动或扩建,op=1/2/3 cat=3 装饰物摆放/移动/拆除)。
// ACK = u8 status + 请求体回显;预置小屋请求回 64 字节且回显 op 改为 0。
func dnlBuildAction(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 25 || len(env.plain) < 9 {
		return nil
	}
	body := env.plain
	op := binary.LittleEndian.Uint32(body[0:4])
	cat := body[4]
	ctx := context.Background()
	role := env.role.ID

	// 切换主题:fields[0]=背景, fields[1]=天气, fields[2]=地板(65535 = 不改)。
	if op == 2 && cat == 1 && len(body) >= 17 {
		bg := binary.LittleEndian.Uint32(body[5:9])
		weather := binary.LittleEndian.Uint32(body[9:13])
		tile := binary.LittleEndian.Uint32(body[13:17])
		oldBg, oldTile, oldWeather, _ := env.store.DnlTheme(ctx, role)
		nb := dnlThemeValue(bg, oldBg)
		nt := dnlThemeValue(tile, oldTile)
		nw := dnlThemeValue(weather, oldWeather)
		_ = env.store.DnlSaveTheme(ctx, role, nb, nt, nw)
		env.log("dnl_theme_saved", map[string]any{"background": nb, "tile": nt, "weather": nw})
	}

	parts := make([]uint32, 10)
	if len(body) >= 45 {
		for i := 0; i < 10; i++ {
			parts[i] = binary.LittleEndian.Uint32(body[5+i*4 : 9+i*4])
		}
	}

	if op == 1 && cat == 2 {
		if parts[3] == 5 {
			_ = env.store.DnlSetLandmarkPos(ctx, role, parts[4], parts[5])
		} else {
			_ = env.store.DnlRecordBuilding(ctx, role, parts[3], parts[4], parts[5], 1)
		}
	}

	prebuild := dnlIsPrebuildCottage(op, cat, parts)
	var ack []byte
	if prebuild {
		ack = make([]byte, 64)
		ack[0] = 1
		n := len(body)
		if n > 63 {
			n = 63
		}
		copy(ack[1:], body[:n])
		binary.LittleEndian.PutUint32(ack[1:5], 0)
	} else {
		ack = dnlBuildAck(1, body)
	}

	var (
		upgradedLandmark     bool
		movedBuilding        bool
		decorationPlacedOk   bool
		decorationBagChanged bool
		decoRemoved          bool
		decoRefundItem       uint32
	)

	if op == 2 && cat == 2 {
		buildType, gx, gy := parts[3], parts[4], parts[5]
		if parts[6] != 0 || parts[7] != 0 {
			mt, ml, moved, _ := env.store.DnlMoveBuilding(ctx, role, parts[6], parts[7], gx, gy, buildType)
			movedBuilding = moved
			if len(ack) >= 39 {
				ack[38] = 0
				ack[0] = 0
				if moved {
					ack[0] = 1
				}
			}
			env.log("dnl_building_move", map[string]any{
				"type": buildType, "from_x": parts[6], "from_y": parts[7], "to_x": gx, "to_y": gy,
				"ok": moved, "moved_type": mt, "moved_level": ml,
			})
		} else {
			ok, msg := dnlTryUpgradeBuilding(env, buildType, gx, gy, parts[6], parts[7])
			if ok {
				upgradedLandmark = true
				if len(ack) >= 39 {
					binary.LittleEndian.PutUint32(ack[30:34], 0)
					binary.LittleEndian.PutUint32(ack[34:38], 0)
					ack[38] = 1
				}
			} else if len(ack) >= 39 {
				binary.LittleEndian.PutUint32(ack[30:34], 1)
				binary.LittleEndian.PutUint32(ack[34:38], 1)
				ack[38] = 0
			}
			env.log("dnl_building_upgrade", map[string]any{"type": buildType, "x": gx, "y": gy, "ok": ok, "msg": msg})
		}
	}

	if op == 1 && cat == 3 {
		objIdx := parts[3]
		if costItem, ok := dnlDecorationBuildCosts[objIdx]; !ok {
			ack[0] = 0
			env.log("dnl_deco_unknown_index", map[string]any{"index": objIdx})
		} else if fromBag, ok := dnlDeductOneItem(env, costItem); ok {
			_ = env.store.DnlRecordDecoration(ctx, role, objIdx, parts[4], parts[5])
			decorationBagChanged = fromBag
			decorationPlacedOk = true
			env.log("dnl_deco_placed", map[string]any{"index": objIdx, "cost_item": costItem, "x": parts[4], "y": parts[5], "from_bag": fromBag})
		} else {
			ack[0] = 0
			env.log("dnl_deco_place_failed", map[string]any{"index": objIdx, "cost_item": costItem})
		}
	}

	if op == 2 && cat == 3 {
		objIdx := parts[3]
		toX, toY, fromX, fromY := parts[4], parts[5], parts[6], parts[7]
		moved, err := env.store.DnlMoveDecoration(ctx, role, objIdx, fromX, fromY, toX, toY)
		if err != nil || !moved {
			ack[0] = 0
		}
		env.log("dnl_deco_move", map[string]any{"index": objIdx, "from_x": fromX, "from_y": fromY, "to_x": toX, "to_y": toY, "ok": moved && err == nil})
	}

	if op == 3 && cat == 3 {
		posX, posY := parts[4], parts[5]
		idx, ok, _ := env.store.DnlRemoveDecorationAt(ctx, role, posX, posY)
		decoRemoved = true
		ack[0] = 1
		if ok {
			decoRefundItem = dnlDecorationBuildCosts[idx]
		}
		env.log("dnl_deco_remove", map[string]any{"x": posX, "y": posY, "removed_index": idx, "found": ok, "refund_item": decoRefundItem})
	}

	if err := env.send(1, 1922, ack); err != nil {
		return err
	}

	if op == 1 && cat == 3 && decorationPlacedOk {
		_ = dnlSendBags(env)
		if decorationBagChanged {
			return dnlSendMaterialBag(env)
		}
	}
	if op == 3 && cat == 3 && decoRemoved && decoRefundItem > 0 {
		origin := fmt.Sprintf("dnl-deco-return:%d:%d:%d", role, decoRefundItem, time.Now().UnixNano())
		if dnlGrantBagReward(env, origin, decoRefundItem, 1) {
			env.log("dnl_deco_refund", map[string]any{"item": decoRefundItem})
		}
		_ = dnlSendBags(env)
	}
	if movedBuilding || (op == 2 && cat == 1) {
		// C# 此处 SendOwnTownAsync(CN2081) 全量重发家园布局:客户端先清场再按最新坐标重建。
		if err := dnlSendOwnTown(env); err != nil {
			return err
		}
	}
	if upgradedLandmark {
		// C# SendDnlTutorialSyncAsync + OwnTown + 材料袋 + 印章 + 背包。
		if err := dnlSendDailyVisitor(env); err != nil {
			return err
		}
		if state, err := env.store.DnlState(ctx, role); err == nil && state.TutorialStep >= 6 {
			if err = dnlSendNpcList(env); err != nil {
				return err
			}
		}
		if err := dnlSendOwnTown(env); err != nil {
			return err
		}
		if err := dnlSendMaterialBag(env); err != nil {
			return err
		}
		if seal, err := env.store.DnlSealBalance(ctx, role); err == nil {
			if err = dnlSendSeal(env, seal); err != nil {
				return err
			}
		}
		_ = dnlSendBags(env)
	}
	return nil
}
