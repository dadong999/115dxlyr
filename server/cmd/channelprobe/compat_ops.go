package main

import (
	"context"
	"fmt"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// compatOpEnv carries the per-frame context the CN 115 compatibility handlers
// need.
type compatOpEnv struct {
	store *characters.Store
	role  *characters.Role
	send  func(kind byte, id uint16, payload []byte) error
	event func(map[string]any)
	plain []byte
	// raw is the full client frame (13-byte header + encrypted body). Handlers
	// that mirror a C# frame.Length check need it.
	raw      []byte
	op       uint16
	seq      uint16
	session  string
	inTown   func() bool
	itemInfo func(template uint32) (kind string, stackable bool, stackLimit uint32, ok bool)
}

func (e compatOpEnv) town() bool {
	if e.inTown == nil {
		return true
	}
	return e.inTown()
}

// account returns the account that owns the selected character.
func (e compatOpEnv) account() string {
	if e.store == nil || e.role == nil {
		return ""
	}
	account, err := e.store.AccountOf(context.Background(), e.role.ID)
	if err != nil {
		return ""
	}
	return account
}

// machineLevel and machineEndurance read the saved disassembler machine so the
// N205 expert state can be re-projected after a committed maintenance.
func (e compatOpEnv) log(kind string, extra map[string]any) {
	if e.event == nil {
		return
	}
	m := map[string]any{"kind": kind, "command": e.op, "request_hex": fmt.Sprintf("%x", e.plain)}
	if e.role != nil {
		m["role"] = e.role.ID
	}
	for k, v := range extra {
		m[k] = v
	}
	e.event(m)
}

func (e compatOpEnv) roleID() int64 {
	if e.role == nil {
		return 0
	}
	return e.role.ID
}

// cn115PushBags mirrors inventory.SendBagsAsync: the main inventory snapshot.
func cn115PushBags(env compatOpEnv) error {
	ctx := context.Background()
	items, err := env.store.Items(ctx, env.roleID())
	if err != nil {
		return nil
	}
	gold, err := env.store.Gold(ctx, env.roleID())
	if err != nil {
		return nil
	}
	return env.send(0, 13, gamewire.MainInventorySnapshot(items, gold))
}
