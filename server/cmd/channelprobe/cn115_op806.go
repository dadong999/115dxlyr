package main

import (
	"context"
	"math/rand"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(806, compatNpcFavor) }

type compatFavorState struct {
	Npc    uint32 `json:"npc"`
	Point  uint32 `json:"point"`
	Day    int    `json:"day"`
	Count  byte   `json:"count"`
	Colors [4]byte
}

func compatNpcFavor(env compatOpEnv) error {
	req, err := gamewire.ParseNpcFavor(env.plain)
	if err != nil || env.role == nil || env.favor == nil {
		return env.send(1, 806, gamewire.CompatFail8(1))
	}
	var npc *catalog.NpcFavorNPC
	var ok bool
	if req.Operation == 1 {
		npc, ok = env.favor.Find(req.Npc)
	} else {
		npc, ok = env.favor.GiftRecipient(req.Npc)
	}
	if !ok || npc == nil || int(env.role.Level) < int(env.favor.MinimumLevel) {
		env.log("compat_npc_favor_rejected", map[string]any{"npc": req.Npc, "operation": req.Operation, "reason": "npc rules or level"})
		return env.send(1, 806, gamewire.CompatFail8(1))
	}
	states := map[uint32]*compatFavorState{}
	env.load("npc.favor", &states)
	st := states[npc.ID]
	if st == nil {
		st = &compatFavorState{Npc: npc.ID}
		states[npc.ID] = st
	}
	now := time.Now().UTC().Add(8 * time.Hour)
	day := now.Year()*10000 + int(now.Month())*100 + now.Day()
	if st.Day != day {
		st.Day, st.Count = day, 0
	}
	var reply []byte
	if req.Operation == 1 {
		if st.Point < uint32(npc.Maximum()) {
			return env.send(1, 806, gamewire.CompatFail8(1))
		}
		for _, c := range req.Colors {
			if c.Slot != 4 && !env.favor.Colors[c.Value] {
				return env.send(1, 806, gamewire.CompatFail8(1))
			}
		}
		for _, c := range req.Colors {
			if c.Slot == 4 {
				st.Colors = [4]byte{}
			} else {
				st.Colors[c.Slot] = c.Value
			}
		}
		reply = gamewire.NpcFavorDyeResult(req.Npc, req.Colors)
	} else {
		var template uint32
		switch {
		case req.Operation == 2 && req.Space == 0 && req.Slot >= 0:
			items, itemsErr := env.store.Items(context.Background(), env.roleID())
			if itemsErr != nil {
				return env.send(1, 806, gamewire.CompatFail8(1))
			}
			found := false
			for _, it := range items {
				if it.Space == 0 && it.Slot == uint16(req.Slot) && it.Template != 0 {
					template, found = it.Template, true
					break
				}
			}
			if !found {
				return env.send(1, 806, gamewire.CompatFail8(1))
			}
		case req.Operation == 0 && req.Space == 36:
			ids := characters.SharedMaterialIDsCN()
			idx := int(req.Slot) - characters.FirstSharedMaterialSlotCN
			if idx < 0 || idx >= len(ids) {
				return env.send(1, 806, gamewire.CompatFail8(1))
			}
			template = ids[idx]
		default:
			return env.send(1, 806, gamewire.CompatFail8(1))
		}
		gift, quoted := env.favor.Quote(npc.ID, template)
		if !quoted || st.Count >= env.favor.DailyLimit || st.Point >= uint32(npc.Maximum()) {
			env.log("compat_npc_favor_gift_rejected", map[string]any{"npc": req.Npc, "item": template, "quoted": quoted})
			return env.send(1, 806, gamewire.CompatFail8(1))
		}
		if _, cerr := env.store.ConsumeStackableCount(context.Background(), env.roleID(), uint16(req.Slot), template, gift.Count); cerr != nil {
			env.log("compat_npc_favor_consume_failed", map[string]any{"error": cerr.Error()})
			return env.send(1, 806, gamewire.CompatFail8(1))
		}
		roll := gift.Min
		if gift.Max > gift.Min {
			roll += int32(rand.Intn(int(gift.Max-gift.Min) + 1))
		}
		room := int32(npc.Maximum()) - int32(st.Point)
		if roll > room {
			roll = room
		}
		st.Point += uint32(roll)
		st.Count++
		reply = gamewire.NpcFavorGiftResult(req.Operation, req.Npc, uint16(roll), st.Point, 0)
		if items, ierr := env.store.Items(context.Background(), env.roleID()); ierr == nil {
			if gold, gerr := env.store.Gold(context.Background(), env.roleID()); gerr == nil {
				if err := env.send(0, 13, gamewire.MainInventorySnapshot(items, gold)); err != nil {
					return err
				}
			}
		}
	}
	if err := env.save("npc.favor", states); err != nil {
		env.log("compat_npc_favor_save_error", map[string]any{"error": err.Error()})
	}
	if err := env.send(1, 806, reply); err != nil {
		return err
	}
	env.log("compat_npc_favor", map[string]any{"npc": req.Npc, "operation": req.Operation, "point": st.Point})
	return nil
}
