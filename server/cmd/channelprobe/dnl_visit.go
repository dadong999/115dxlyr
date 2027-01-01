package main

import (
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"time"
)

func dnlLoginPosition(saved characters.Position) characters.Position {
	if !dnlIsHomeTown(saved.Town) {
		return saved
	}
	back := dnlLoginFallbackPosition
	if saved.Return != nil && !dnlIsHomeTown(saved.Return.Town) {
		anchor := *saved.Return
		anchor.Return = nil
		back.Return = &anchor
	}
	return back
}

// The owning connection handles deferred layouts in its normal read loop.
// A selection or area change cancels any layout left by the previous visit.
type dnlVisit struct {
	role int64
	town uint32
	last time.Time
	due  []time.Time
}

func (v *dnlVisit) deadline() time.Time {
	if len(v.due) == 0 {
		return time.Time{}
	}
	return v.due[0]
}
func (v *dnlVisit) enter(env compatOpEnv, town uint32, now time.Time) error {
	*v = dnlVisit{}
	if town != 38 && !dnlIsHomeTown(town) {
		return nil
	}
	if err := dnlSendVillageEntry(env); err != nil {
		return err
	}
	v.role, v.town = env.roleID(), town
	if dnlIsHomeTown(town) {
		v.due = []time.Time{now.Add(2500 * time.Millisecond), now.Add(6 * time.Second), now.Add(11 * time.Second)}
	}
	return nil
}
func (v *dnlVisit) refresh(env compatOpEnv, now time.Time) error {
	for len(v.due) > 0 && !now.Before(v.due[0]) {
		v.due = v.due[1:]
	}
	if env.roleID() != v.role || !dnlIsHomeTown(v.town) || now.Sub(v.last) < 1500*time.Millisecond {
		return nil
	}
	v.last = now
	return dnlSendVillageRefresh(env)
}
func (v *dnlVisit) arrive(env compatOpEnv, pos characters.Position, op uint16, body []byte, now time.Time) error {
	if op == 36 {
		req, err := gamewire.DecodeAreaChange(body)
		if err != nil || req.Town != pos.Town || req.Area != pos.Area {
			return nil
		}
		return v.enter(env, pos.Town, now)
	}
	if op != 35 || !dnlIsHomeTown(pos.Town) {
		return nil
	}
	if v.role != env.roleID() || v.town != pos.Town {
		return v.enter(env, pos.Town, now)
	}
	return v.refresh(env, now)
}
