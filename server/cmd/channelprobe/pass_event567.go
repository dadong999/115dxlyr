package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// passRuntime567 holds the pass catalogs needed by the 2486 claim handler.
type passRuntime567State struct {
	plans   map[uint32]*characters.PassPlan567
	regular *catalog.PassEvent567
	tickets *catalog.UpgradeTicketCatalog
}

var passRuntime567 passRuntime567State

func initPassRuntime567(plans map[uint32]*characters.PassPlan567, regular *catalog.PassEvent567, tickets *catalog.UpgradeTicketCatalog) {
	passRuntime567 = passRuntime567State{plans: plans, regular: regular, tickets: tickets}
}

func passCharacterLevel567(plan *characters.PassPlan567, exp uint32) (int, uint32) {
	level := 1
	for level < len(plan.LevelExp) && exp >= plan.LevelExp[level] {
		level++
	}
	if level < 1 {
		level = 1
	}
	return level, exp - plan.LevelExp[level-1]
}

func passCharacterView567(plan *characters.PassPlan567, st characters.PassState567) []gamewire.RaidPacket {
	level, inLevel := passCharacterLevel567(plan, st.Exp)
	tier := byte(0)
	if st.Premium {
		tier = 1
	}
	state := gamewire.PassStateBody567(plan.ID, tier, uint32(level), inLevel)
	daily := make([]gamewire.PassMissionRow567, 0, 4)
	for i, m := range plan.Daily {
		if i >= len(st.Daily) {
			break
		}
		daily = append(daily, gamewire.PassMissionRow567{Mission: uint16(m.ID), Progress: st.Daily[i], Completed: st.Daily[i] >= m.Goal})
	}
	repeat := make([]gamewire.PassMissionRow567, 0, 8)
	for i, m := range plan.Weekly {
		if i >= len(st.Weekly) || i >= 8 {
			break
		}
		repeat = append(repeat, gamewire.PassMissionRow567{Mission: uint16(m.ID), Progress: st.Weekly[i]})
	}
	cap := uint32(plan.LevelExp[len(plan.LevelExp)-1])
	missions := gamewire.PassMissionBody567(plan.ID, st.Exp, cap, daily, repeat)
	rewards := gamewire.PassRewardBody567(plan.ID, st.Claimed[0], st.Claimed[1])
	return []gamewire.RaidPacket{
		{Kind: 0, ID: gamewire.PassStateNotification567, Body: state},
		{Kind: 0, ID: gamewire.PassMissionNotification567, Body: missions},
		{Kind: 0, ID: gamewire.PassRewardNotification567, Body: rewards},
	}
}

func passRegularPackets567(pass *catalog.PassEvent567, v characters.PassEventView567, now time.Time) []gamewire.RaidPacket {
	tier := byte(0)
	if v.Tier == 1 {
		tier = 1
	}
	state := gamewire.PassStateBody567(uint32(pass.Event), tier, uint32(v.Level), uint32(v.InLevelExp))
	daily := make([]gamewire.PassMissionRow567, 0, 4)
	for _, r := range v.Daily {
		daily = append(daily, gamewire.PassMissionRow567{Mission: r.Mission, Progress: r.Progress, Completed: r.Completed})
	}
	repeat := make([]gamewire.PassMissionRow567, 0, 8)
	for _, r := range v.Repeat {
		repeat = append(repeat, gamewire.PassMissionRow567{Mission: r.Mission, Progress: r.Progress})
	}
	missions := gamewire.PassMissionBody567(uint32(pass.Event), uint32(v.WeekExp), uint32(v.Cap), daily, repeat)
	free, paid := v.Free, v.Paid
	for lv := 1; lv <= v.Level; lv++ {
		bit := uint64(1) << uint(lv-1)
		if _, ok := pass.RewardFor(lv, 0); !ok {
			free |= bit
		}
		if v.Tier != 1 {
			paid |= bit
		} else if _, ok := pass.RewardFor(lv, 1); !ok {
			paid |= bit
		}
	}
	rewards := gamewire.PassRewardBody567(uint32(pass.Event), free, paid)
	return []gamewire.RaidPacket{
		{Kind: 0, ID: gamewire.PassStateNotification567, Body: state},
		{Kind: 0, ID: gamewire.PassMissionNotification567, Body: missions},
		{Kind: 0, ID: gamewire.PassRewardNotification567, Body: rewards},
	}
}

// pushPasses567 sends the current state of both character passes and the
// ordinary battle pass (2763) to the client.
func (s *activitySession) pushPasses567(now time.Time, fatigueUsed16 uint16) {
	fatigueUsed := fatigueUsed16
	if s == nil || s.store == nil || s.role == 0 || s.send == nil {
		return
	}
	ctx := context.Background()
	if regular := passRuntime567.regular; regular != nil {
		if view, err := s.store.PassEventTown567(ctx, s.role, regular, fatigueUsed, now); err != nil {
			s.report("pass-event-town", err)
		} else {
			for _, p := range passRegularPackets567(regular, view, now) {
				if err := s.send(p.Kind, p.ID, p.Body); err != nil {
					return
				}
			}
		}
	}
	if len(s.passes567) == 0 {
		return
	}
	for _, id := range []uint32{802, 2698} {
		plan := s.passes567[id]
		if plan == nil {
			continue
		}
		res, err := s.store.ApplyPass567(ctx, s.role, plan, characters.PassAction567{At: now, Visit: true})
		if err != nil {
			s.report("pass-character-push", err)
			continue
		}
		for _, p := range passCharacterView567(plan, res.PassState567) {
			if err := s.send(p.Kind, p.ID, p.Body); err != nil {
				return
			}
		}
	}
}

func passRewardResolver567(t *catalog.UpgradeTicketCatalog) func(uint32, uint32) (characters.PassEventReward567, bool) {
	return func(template, count uint32) (characters.PassEventReward567, bool) {
		if t == nil {
			return characters.PassEventReward567{}, false
		}
		it, ok := t.StackableDef(template)
		if !ok || !it.Stackable {
			return characters.PassEventReward567{}, false
		}
		return characters.PassEventReward567{Template: template, Count: count, Kind: it.Kind, StackLimit: catalog.EffectiveStackLimit(it.StackLimit)}, true
	}
}

// handlePassClaim567 implements C2486/C2487 for both character passes and the
// ordinary battle pass. The CN 56.7.15 client uses 2487 for claim requests.
func handlePassClaim567(env compatOpEnv) error {
	replyOp := env.op
	if replyOp != 2486 && replyOp != 2487 {
		replyOp = 2487
	}
	req, err := gamewire.ParsePassClaim(env.plain)
	if err != nil || env.store == nil || env.role == nil {
		return env.send(1, replyOp, gamewire.PassClaimReply(false))
	}
	now := time.Now()
	all := req.Paid
	tier := int(req.Kind)
	level := int(req.Value)
	ctx := context.Background()

	if plan := passRuntime567.plans[req.EventID]; plan != nil {
		action := characters.PassAction567{At: now, Claim: true, Track: tier, Level: level}
		if all {
			action.Level = 0
		}
		_, claimErr := env.store.ApplyPass567(ctx, env.role.ID, plan, action)
		if claimErr != nil {
			env.log("compat_pass_claim_rejected", map[string]any{"event": req.EventID, "tier": tier, "level": level, "all": all, "error": claimErr.Error()})
			if !errors.Is(claimErr, characters.ErrCNMailCapacity) {
				return env.send(1, replyOp, gamewire.PassClaimReply(false))
			}
			return env.send(1, replyOp, gamewire.PassClaimReply(false))
		}
		if err = env.send(1, replyOp, gamewire.PassClaimReply(true)); err != nil {
			return err
		}
		env.log("compat_pass_claim", map[string]any{"event": req.EventID, "tier": tier, "level": level, "all": all, "granted": true})
		sendPassNotifications(env, now)
		return nil
	}
	if regular := passRuntime567.regular; regular != nil && req.EventID == uint32(regular.Event) {
		granted, _, claimErr := env.store.ClaimPassEvent567(ctx, env.role.ID, regular, tier, all, level, now, passRewardResolver567(passRuntime567.tickets))
		if claimErr != nil {
			env.log("compat_pass_claim_rejected", map[string]any{"event": req.EventID, "tier": tier, "level": level, "all": all, "error": claimErr.Error()})
			return env.send(1, replyOp, gamewire.PassClaimReply(false))
		}
		if err = env.send(1, replyOp, gamewire.PassClaimReply(granted)); err != nil {
			return err
		}
		env.log("compat_pass_claim", map[string]any{"event": req.EventID, "tier": tier, "level": level, "all": all, "granted": granted})
		sendPassNotifications(env, now)
		return nil
	}
	env.log("compat_pass_claim_denied", map[string]any{"event": req.EventID, "paid": req.Paid, "kind": req.Kind})
	return env.send(1, replyOp, gamewire.PassClaimReply(false))
}

// sendPassNotifications resends 2996/2997/2998 after a claim without needing
// the activity session (compat handler context).
func sendPassNotifications(env compatOpEnv, now time.Time) {
	if env.store == nil || env.role == nil || env.send == nil {
		return
	}
	ctx := context.Background()
	if regular := passRuntime567.regular; regular != nil {
		if view, err := env.store.PassEventTown567(ctx, env.role.ID, regular, env.role.FatigueUsed, now); err == nil {
			for _, p := range passRegularPackets567(regular, view, now) {
				if env.send(p.Kind, p.ID, p.Body) != nil {
					return
				}
			}
		}
	}
	for _, id := range []uint32{802, 2698} {
		plan := passRuntime567.plans[id]
		if plan == nil {
			continue
		}
		if res, err := env.store.ApplyPass567(ctx, env.role.ID, plan, characters.PassAction567{At: now, Visit: true}); err == nil {
			for _, p := range passCharacterView567(plan, res.PassState567) {
				if env.send(p.Kind, p.ID, p.Body) != nil {
					return
				}
			}
		}
	}
}

// activatePassCertificate567 handles using a pass contract/certificate item.
func activatePassCertificate567(store *characters.Store, role *characters.Role, template uint32, now time.Time) (bool, error) {
	if store == nil || role == nil {
		return false, fmt.Errorf("pass unavailable")
	}
	ctx := context.Background()
	if plan := passRuntime567.plans[802]; plan != nil && plan.Ticket == template {
		_, err := store.ApplyPass567(ctx, role.ID, plan, characters.PassAction567{At: now, Activate: true})
		return err == nil, err
	}
	if plan := passRuntime567.plans[2698]; plan != nil && plan.Ticket == template {
		_, err := store.ApplyPass567(ctx, role.ID, plan, characters.PassAction567{At: now, Activate: true})
		return err == nil, err
	}
	if regular := passRuntime567.regular; regular != nil && regular.Certificate == template {
		_, changed, err := store.ActivatePassEvent567(ctx, role.ID, regular, now)
		return changed, err
	}
	return false, nil
}
