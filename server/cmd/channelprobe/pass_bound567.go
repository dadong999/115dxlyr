package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// Older saves may refer to a deleted role or a role that changed jobs.
// Never treat that pass as unbound or manufacture a replacement profile.
var errStalePassBinding567 = errors.New("stale pass character binding")

// Project the verified native progress fields only. Weekly fixed attendance
// is retained in the authoritative store and its XP is included, but its
// independent native field has not been mapped; do not invent a wire mapping.
func syncNativeCharacterPassBound567(store *characters.Store, plan *characters.PassPlan567, send attendanceSender, log func(map[string]any)) error {
	st, slot, err := store.NativePassProfile567(context.Background(), plan)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, characters.ErrPassRole567) {
		return fmt.Errorf("%w: %w", errStalePassBinding567, err)
	}
	if err != nil {
		return err
	}
	if st.Role == 0 {
		return nil
	}
	if len(plan.Daily) != 4 || len(plan.Weekly) != 6 || st.Weekly[0] > plan.Weekly[0].Goal {
		return fmt.Errorf("invalid pass mission plan or fixed progress")
	}
	var daily [4]gamewire.CharacterPassMission567
	var weekly [5]gamewire.CharacterPassMission567
	for i, m := range plan.Daily {
		daily[i] = gamewire.CharacterPassMission567{ID: m.ID, Goal: m.Goal, Progress: st.Daily[i]}
	}
	for i, m := range plan.Weekly[1:] {
		weekly[i] = gamewire.CharacterPassMission567{ID: m.ID, Goal: m.Goal, Progress: st.Weekly[i+1]}
	}
	op, body := gamewire.CharacterPassBound567(plan.ID, slot, uint16(plan.Level(st)), st.Exp, st.Premium, daily, weekly, st.Claimed)
	if body == nil {
		return fmt.Errorf("invalid bound pass projection")
	}
	if err = send(0, op, body); err != nil {
		return err
	}
	if log != nil {
		log(map[string]any{"kind": "character_pass_bound_profile", "event": plan.ID, "opcode": op, "slot": slot, "role": st.Role, "bytes": len(body), "xp": st.Exp, "fixed_weekly_progress_retained_not_projected": st.Weekly[0]})
	}
	return nil
}
