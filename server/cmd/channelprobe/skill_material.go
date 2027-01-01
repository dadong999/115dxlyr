package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/tutorial"
)

// Commands are serial on one game connection. Bind replays to the same
// character and body, including across room transitions on this connection.
type skillMaterialUse struct {
	role        int64
	sequence    uint16
	body, reply []byte
	err         error
}

// Keep debit and pass progress on the same rule: practice casts and free
// event casts never spend cubes and therefore never count as cube spending.
func freeSkillMaterials(scene *tutorial.Session) bool {
	return scene != nil && (scene.Dungeon.TrainingRoom ||
		scene.Dungeon.ID == catalog.DestinyDungeonID || scene.Dungeon.ID == catalog.Destiny3DungeonID)
}

func (u *skillMaterialUse) apply(scene *tutorial.Session, role int64, seq uint16, r characters.DiscardRequest) ([]byte, bool, error) {
	if u.role == role && u.reply != nil && seq == u.sequence {
		if bytes.Equal(r.Body, u.body) {
			return u.reply, true, u.err
		}
		return gamewire.SkillMaterialReply(r.Space, r.Slot, r.Count, false), true, entryDenied("技能消耗请求不一致。")
	}
	if u.role == role && u.reply != nil && int16(seq-u.sequence) < 0 {
		return gamewire.SkillMaterialReply(r.Space, r.Slot, r.Count, false), true, entryDenied("技能消耗请求已失效。")
	}
	var err error
	replyReason := byte(2)
	contract := r.Reason == 3 || r.Reason == 5
	if contract {
		replyReason = r.Reason
	}
	sceneReady := scene != nil && scene.Active && scene.Loaded && !scene.PlayerDead() && !scene.Completed && !scene.RaidRoomCleared && scene.ResultPackets == nil && scene.Role == role && int64(scene.Actor) == role && scene.Store != nil && !scene.Odyssey
	switch {
	case contract:
		// Crystal contract consumption (C# Cn115CubeContract.Consume): one
		// shared-slot entry whose material/count matches the active selection.
		if r.Space != 0 || r.Count == 0 || !characters.IsSharedSlotCN(r.Slot) || !sceneReady || !scene.Normal {
			err = entryDenied("晶体契约当前无法生效。")
		} else if !characters.MatchesSharedMaterialCN(r.Slot, r.Template) {
			err = entryDenied("晶体契约材料与共享栏位不匹配。")
		} else {
			var state compatCubeState
			raw, ok, readErr := scene.Store.CompatRead(context.Background(), role, "cube.contract")
			if readErr != nil || !ok || json.Unmarshal(raw, &state) != nil || state.Selection == 0xff || state.Material == 0 || state.Material != r.Template || state.Count != r.Count {
				err = entryDenied("当前未启用对应的晶体契约。")
			} else if freeSkillMaterials(scene) {
			} else {
				_, err = scene.Store.ConsumeStackableCount(context.Background(), role, r.Slot, r.Template, r.Count)
				if errors.Is(err, sql.ErrNoRows) || errors.Is(err, characters.ErrInsufficientStack) {
					err = entryDenied("晶体契约材料不足或格位已变动，请检查背包。")
				}
			}
		}
	case r.Reason != 2 || r.Space != 0 || r.Slot < 3 || r.Count == 0:
		err = entryDenied("技能材料或背包位置无效。")
	case characters.IsSharedSlotCN(r.Slot) && !characters.MatchesSharedMaterialCN(r.Slot, r.Template):
		err = entryDenied("技能材料与共享栏位不匹配。")
	case !characters.IsSharedSlotCN(r.Slot) && r.Template != 3037:
		err = entryDenied("技能材料或背包位置无效。")
	case !sceneReady || !scene.Normal:
		err = entryDenied("当前无法消耗技能材料。")
	case freeSkillMaterials(scene):
	default:
		_, err = scene.Store.ConsumeStackableCount(context.Background(), role, r.Slot, r.Template, r.Count)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, characters.ErrInsufficientStack) {
			err = entryDenied("技能材料不足或格位已变动，请检查背包。")
		}
	}
	reply := gamewire.SkillMaterialReplyReason(r.Space, r.Slot, r.Count, replyReason, err == nil)
	*u = skillMaterialUse{role: role, sequence: seq, body: r.Body, reply: reply, err: err}
	return reply, false, err
}
