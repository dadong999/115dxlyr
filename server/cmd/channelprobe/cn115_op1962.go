package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1962, compatOp1962ChoiceTransform) }

func compatOp1962ChoiceTransform(env compatOpEnv) error {
	if _, err := gamewire.ParseChoiceTransformation(env.plain); err != nil {
		return env.send(1, env.op, gamewire.ChoiceTransformFailure(1))
	}
	env.log("compat_choice_transform_unavailable", nil)
	return env.send(1, env.op, gamewire.ChoiceTransformFailure(1))
}
