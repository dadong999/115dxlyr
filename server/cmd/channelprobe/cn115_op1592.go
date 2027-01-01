package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1592, compatOp1592WeaponMorph) }

func compatOp1592WeaponMorph(env compatOpEnv) error {
	env.log("compat_weapon_morph_unavailable", nil)
	return env.send(1, env.op, gamewire.CompatFail8(1))
}
