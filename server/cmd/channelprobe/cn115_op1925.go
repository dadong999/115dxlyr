package main

import (
	"context"
	"encoding/binary"
	"time"
)

func init() { registerCn115Proto(1925, dnlFarm) }

// dnlFarm mirrors Cn115DnlFarmHandler (C1925):u8 mode + u32 plotID + u32 seedItemID。
//
//	mode=1 播种(扣种子袋 1 个,按种子配置算成熟时间) → ACK + CN2086(bagType=4) + CN2082
//	mode=2 铲除(移除地块) → ACK
//	mode=3 收获(作物入材料袋,推进每日任务) → ACK + CN2086(bagType=1) + CN2076
func dnlFarm(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 21 || len(env.plain) < 9 {
		return nil
	}
	mode := env.plain[0]
	plotID := binary.LittleEndian.Uint32(env.plain[1:5])
	param3 := binary.LittleEndian.Uint32(env.plain[5:9])
	ctx := context.Background()
	now := uint32(time.Now().Unix())

	switch mode {
	case 1:
		seed, ok := dnlFarmSeeds[param3]
		if !ok {
			env.log("dnl_farm_plant_not_seed", map[string]any{"plot": plotID, "item": param3})
			return dnlFarmAck(env, 0)
		}
		have, err := env.store.DnlBag4Count(ctx, env.role.ID, param3)
		if err != nil || have == 0 {
			env.log("dnl_farm_plant_no_seed", map[string]any{"plot": plotID, "seed": param3})
			return dnlFarmAck(env, 0)
		}
		mature, ok, err := env.store.DnlAddFarmPlot(ctx, env.role.ID, plotID, param3, seed.GrowSec, now)
		if err != nil || !ok {
			env.log("dnl_farm_plant_occupied", map[string]any{"plot": plotID})
			return dnlFarmAck(env, 0)
		}
		if _, err = env.store.DnlBag4Remove(ctx, env.role.ID, param3, 1); err != nil {
			return nil
		}
		env.log("dnl_farm_plant_ok", map[string]any{"plot": plotID, "seed": param3, "grown": seed.GrowSec, "mature": mature})
		if err = dnlFarmAck(env, 1); err != nil {
			return err
		}
		if err = dnlSendBag4(env); err != nil {
			return err
		}
		return dnlSendFarmPlots(env)

	case 2:
		removed, _, err := env.store.DnlRemoveFarmPlot(ctx, env.role.ID, plotID)
		if err != nil {
			return nil
		}
		env.log("dnl_farm_remove", map[string]any{"plot": plotID, "removed_seed": removed})
		return dnlFarmAck(env, 1)

	case 3:
		seedOnPlot, err := env.store.DnlFarmPlotSeed(ctx, env.role.ID, plotID)
		if err != nil {
			return nil
		}
		if seedOnPlot == 0 {
			if _, ok := dnlFarmSeeds[param3]; ok {
				seedOnPlot = param3
			}
		}
		crop, ok := dnlFarmSeeds[seedOnPlot]
		if !ok {
			env.log("dnl_farm_harvest_no_plot", map[string]any{"plot": plotID, "param3": param3})
			return dnlFarmAck(env, 0)
		}
		if _, _, err = env.store.DnlRemoveFarmPlot(ctx, env.role.ID, plotID); err != nil {
			return nil
		}
		total, err := env.store.DnlMaterialBagAdd(ctx, crop.CropItemID, crop.YieldCount)
		if err != nil {
			return nil
		}
		env.log("dnl_farm_harvest_ok", map[string]any{"plot": plotID, "seed": seedOnPlot, "crop": crop.CropItemID, "total": total})
		if err = dnlFarmAck(env, 1); err != nil {
			return err
		}
		if err = dnlSendMaterialBag(env); err != nil {
			return err
		}
		return dnlFarmHarvested(env, crop.CropItemID)
	}

	env.log("dnl_farm_unhandled_mode", map[string]any{"mode": mode, "plot": plotID})
	return dnlFarmAck(env, 1)
}
