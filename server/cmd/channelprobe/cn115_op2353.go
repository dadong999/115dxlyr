package main

import (
	"encoding/binary"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2353, compatOp2353WorldBossMode) }

type compatWorldBossState struct {
	Mode            uint32 `json:"mode"`
	NormalDamage    uint64 `json:"normal_damage"`
	ChallengeDamage uint64 `json:"challenge_damage"`
}

func compatOp2353WorldBossMode(env compatOpEnv) error {
	if env.role == nil {
		return nil
	}
	if len(env.plain) != 4 && len(env.plain) != 8 && len(env.plain) != 16 {
		env.log("compat_worldboss_mode_invalid", nil)
		return env.send(1, 2353, []byte{0, 1, 0})
	}
	mode := binary.LittleEndian.Uint32(env.plain)
	if mode > 1 {
		env.log("compat_worldboss_mode_invalid", map[string]any{"mode": mode})
		return env.send(1, 2353, []byte{0, 1, 0})
	}
	state := compatWorldBossState{}
	env.load("worldboss.state", &state)
	state.Mode = mode
	if err := env.save("worldboss.state", state); err != nil {
		env.log("compat_worldboss_save_error", map[string]any{"error": err.Error()})
	}
	if err := env.send(1, 2353, []byte{1}); err != nil {
		return err
	}
	env.log("compat_worldboss_mode", map[string]any{"mode": mode})
	if err := env.send(0, 2762, gamewire.WorldBossModeBody(mode)); err != nil {
		return err
	}
	if err := env.send(0, 2763, gamewire.WorldBossGaugeBody(1, int64(state.NormalDamage), 1, int64(state.ChallengeDamage))); err != nil {
		return err
	}
	return env.send(0, 2768, gamewire.WorldBossRecordBody(int32(mode), 0, 0, 0, 1, 1, false, false))
}
