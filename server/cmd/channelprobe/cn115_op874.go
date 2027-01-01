package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(874, compatOp874ItemTransform) }

func compatOp874ItemTransform(env compatOpEnv) error {
	if _, err := gamewire.ParseItemTransformation(env.plain); err != nil {
		return env.send(1, env.op, gamewire.ItemTransformFailure(1))
	}
	env.log("compat_item_transform_unavailable", nil)
	return env.send(1, env.op, gamewire.ItemTransformFailure(1))
}
