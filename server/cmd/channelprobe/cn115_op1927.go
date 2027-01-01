package main

import (
	"context"
	"encoding/binary"
	"math/rand"
	"time"
)

func init() { registerCn115Proto(1927, dnlFish) }

// dnlFish mirrors Cn115DnlFishHandler (C1927): 6 个 u32
// (u0, u1, action, arg, arg3, mode5)。
//
//	mode5=1 抛竿:baitId=action, rodId=arg3;两者都要在种子/渔具袋有货,各扣 1 个;
//	        抽目标鱼并开启会话,回 status=1 v0=0 v3=目标鱼。
//	mode5=2 收竿:action=0 取消(静默);action=1 手动收竿成功(给目标鱼,回结算页);
//	        action=2 超时/逃跑(给罐头 10332610,回 status=1 v0=1 v2=2 v3=罐头)。
func dnlFish(env compatOpEnv) error {
	if !dnlReady(env) || len(env.raw) < 21 || len(env.plain) < 24 {
		return nil
	}
	action := binary.LittleEndian.Uint32(env.plain[8:12])
	arg := binary.LittleEndian.Uint32(env.plain[12:16])
	arg3 := binary.LittleEndian.Uint32(env.plain[16:20])
	mode5 := binary.LittleEndian.Uint32(env.plain[20:24])
	ctx := context.Background()
	cid := env.role.ID

	switch mode5 {
	case 1:
		baitID, rodID := action, arg3
		baitHave, _ := env.store.DnlBag4Count(ctx, cid, baitID)
		hookHave, _ := env.store.DnlBag4Count(ctx, cid, rodID)
		if baitHave == 0 || hookHave == 0 {
			zero := uint32(0)
			env.log("dnl_fish_no_material", map[string]any{"bait": baitID, "bait_have": baitHave, "hook": rodID, "hook_have": hookHave})
			return dnlFishAck(env, 0, 0, 0, 0, &zero)
		}
		if _, err := env.store.DnlBag4Remove(ctx, cid, baitID, 1); err != nil {
			return nil
		}
		if _, err := env.store.DnlBag4Remove(ctx, cid, rodID, 1); err != nil {
			return nil
		}
		fishID := dnlPickFish(baitID)
		dnlFishMu.Lock()
		dnlFishSessions[cid] = &dnlFishSession{CastAtMs: time.Now().UnixMilli(), BaitID: baitID, RodID: rodID, TargetFishID: fishID}
		dnlFishMu.Unlock()
		if err := dnlSendBag4(env); err != nil {
			return err
		}
		env.log("dnl_fish_cast", map[string]any{"bait": baitID, "hook": rodID, "fish": fishID})
		return dnlFishAck(env, 1, 0, 0, 0, &fishID)

	case 2:
		dnlFishMu.Lock()
		sess := dnlFishSessions[cid]
		if action == 0 {
			delete(dnlFishSessions, cid)
			dnlFishMu.Unlock()
			env.log("dnl_fish_cancel", map[string]any{"had_session": sess != nil})
			return nil
		}
		if sess != nil && sess.Rewarded {
			dnlFishMu.Unlock()
			return nil
		}
		if action == 1 {
			var fishID uint32
			switch {
			case sess != nil && sess.TargetFishID >= 10332595 && sess.TargetFishID <= 10332610:
				fishID = sess.TargetFishID
			case arg >= 10332595 && arg <= 10332610:
				fishID = arg
			default:
				bait := uint32(10332644)
				if sess != nil {
					bait = sess.BaitID
				}
				fishID = dnlPickFish(bait)
			}
			lengthCm := uint32(28 + rand.Intn(67)) // 28..94
			delete(dnlFishSessions, cid)
			dnlFishMu.Unlock()
			total, err := env.store.DnlMaterialBagAdd(ctx, fishID, 1)
			if err != nil {
				return nil
			}
			if err = dnlSendMaterialBag(env); err != nil {
				return err
			}
			env.log("dnl_fish_reel_ok", map[string]any{"fish": fishID, "length": lengthCm, "total": total})
			return dnlFishResult(env, 1, fishID, lengthCm)
		}
		// action != 0/1:超时或逃跑,只对仍存在的会话结算一次(避免重复给罐头)。
		if sess == nil {
			dnlFishMu.Unlock()
			env.log("dnl_fish_fail_ignored", map[string]any{"action": action})
			return nil
		}
		sess.Rewarded = true
		delete(dnlFishSessions, cid)
		dnlFishMu.Unlock()
		const failItem = 10332610
		if _, err := env.store.DnlMaterialBagAdd(ctx, failItem, 1); err != nil {
			return nil
		}
		if err := dnlSendMaterialBag(env); err != nil {
			return err
		}
		env.log("dnl_fish_fail", map[string]any{"action": action, "item": failItem})
		failID := uint32(failItem)
		return dnlFishAck(env, 1, 1, 0, 2, &failID)
	}
	env.log("dnl_fish_other", map[string]any{"mode5": mode5})
	return nil
}
