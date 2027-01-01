package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1346, compatWishItems) }

type compatWishState struct {
	First  []uint32 `json:"first"`
	Second []uint32 `json:"second"`
}

func compatWishItems(env compatOpEnv) error {
	kind, items, err := gamewire.ParseWishItems(env.plain)
	if err != nil || env.role == nil {
		if err != nil {
			env.log("compat_wish_rejected", map[string]any{"error": err.Error()})
		}
		return env.send(1, 1346, gamewire.WishItemsSaved(false))
	}
	state := compatWishState{}
	env.load("wish.items", &state)
	if kind == 0 {
		state.First = items
	} else {
		state.Second = items
	}
	if err := env.save("wish.items", state); err != nil {
		env.log("compat_wish_save_error", map[string]any{"error": err.Error()})
		return env.send(1, 1346, gamewire.WishItemsSaved(false))
	}
	if err := env.send(1, 1346, gamewire.WishItemsSaved(true)); err != nil {
		return err
	}
	env.log("compat_wish_saved", map[string]any{"kind": kind, "count": len(items)})
	return env.send(0, 1280, gamewire.WishItemsSnapshot(state.First, state.Second))
}
