package main

import (
	"context"
)

func init() { registerCn115Proto(1015, cn115Op1015CollectBoxSelect) }

func cn115Op1015CollectBoxSelect(env compatOpEnv) error {
	boxIndex, _, account, ok := cn115CollectBoxTarget(env, env.cats)
	if !ok {
		return nil
	}
	if err := env.store.SaveCollectBoxSelection(context.Background(), account, boxIndex); err != nil {
		env.log("cn115_collect_box_select_error", map[string]any{"error": err.Error()})
		return nil
	}
	if err := env.send(1, 1015, []byte{1, byte(boxIndex)}); err != nil {
		return err
	}
	env.log("cn115_collect_box_select", map[string]any{"box": boxIndex})
	return cn115CollectBoxStates(env, env.cats, account, boxIndex)
}
