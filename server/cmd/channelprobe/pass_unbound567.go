package main

import (
	"context"
	"errors"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// Called on current CN567 roster and on event-list login. A genuine saved
// pass is not overwritten: its full bound progress encoding remains separate.
func syncUnboundCharacterPass567(store *characters.Store, plans map[uint32]*characters.PassPlan567, send attendanceSender, log func(map[string]any)) error {
	for _, id := range []uint32{802, 2698} {
		if plans[id] == nil {
			continue
		}
		unbound, err := store.CharacterPassUnbound567(context.Background(), "local-stage1", id)
		if err != nil {
			if log != nil {
				log(map[string]any{"kind": "character_pass_profile_refused", "event": id, "error": err.Error()})
			}
			continue
		}
		if !unbound {
			if err = syncNativeCharacterPassBound567(store, plans[id], send, log); err != nil {
				if errors.Is(err, errStalePassBinding567) {
					if log != nil {
						log(map[string]any{"kind": "character_pass_profile_refused", "event": id, "error": err.Error()})
					}
					continue
				}
				return err
			}
			continue
		}
		op, body := gamewire.CharacterPassUnbound567(id)
		if err = send(0, op, body); err != nil {
			return err
		}
		if log != nil {
			log(map[string]any{"kind": "character_pass_unbound_profile", "event": id, "opcode": op, "bytes": len(body)})
		}
	}
	return nil
}
