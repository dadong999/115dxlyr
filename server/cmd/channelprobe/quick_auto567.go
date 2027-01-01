package main

import (
	"context"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func restoreQuickAuto567(ctx context.Context, store *characters.Store, role int64, send hotkeySenderCN) error {
	for _, pair := range [][2]byte{{0, 12}, {0, 13}, {1, 26}, {0, 26}} {
		rows, present, e := store.QuickAutoOptions567(ctx, role, pair[0], pair[1])
		if e != nil {
			return e
		}
		b, e := gamewire.QuickAutoSnapshot567(pair[0], pair[1], rows, present)
		if e != nil {
			return e
		}
		if e = send(0, 2822, b); e != nil {
			return e
		}
	}
	return nil
}
func saveQuickAuto567(ctx context.Context, store *characters.Store, role int64, body []byte, send hotkeySenderCN) error {
	scope, group, delta, e := gamewire.DecodeQuickAutoOptions567(body)
	if e != nil {
		return e
	}
	rows, e := store.SaveQuickAutoOptions567(ctx, role, scope, group, delta)
	if e != nil {
		return e
	}
	// Native character group13 echoes a snapshot upon save. Old account scope
	// and character scope26 save without immediate ack; restore on selection.
	if group == 12 || group == 13 {
		b, e := gamewire.QuickAutoSnapshot567(scope, group, rows, true)
		if e != nil {
			return e
		}
		return send(0, 2822, b)
	}
	return nil
}
