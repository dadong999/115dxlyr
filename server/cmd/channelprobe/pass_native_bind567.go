package main

import (
	"context"
	"encoding/binary"
	"fmt"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// Handle current native C681 designation in the authenticated roster, not
// the generic selected-character activity session. Exact captured request:
// event802, operation1, zero-based roster slot68, trailing u32 zero.
func handleNativePassBind567(store *characters.Store, plans map[uint32]*characters.PassPlan567, body []byte, ready bool, send attendanceSender, log func(map[string]any)) (bool, error) {
	if len(body) < 8 {
		return false, nil
	}
	id := binary.LittleEndian.Uint32(body)
	plan := plans[id]
	if plan == nil || binary.LittleEndian.Uint32(body[4:]) != 1 {
		return false, nil
	}
	req, ok := gamewire.ParseCharacterPass567(681, body)
	if !ok {
		req = gamewire.CharacterPassRequest567{Event: id}
	}
	reject := func(e error) (bool, error) {
		if log != nil {
			log(map[string]any{"kind": "native_character_pass_bind_refused", "event": id, "error": e.Error()})
		}
		return true, send(1, 681, gamewire.CharacterPassReply567(681, req, 8))
	}
	if !ready || !ok || len(body) != 16 || binary.LittleEndian.Uint32(body[12:]) != 0 {
		return reject(fmt.Errorf("invalid native designation envelope or context"))
	}
	n := binary.LittleEndian.Uint32(body[8:])
	if n >= characters.ExpandedCharacterSlots {
		return reject(fmt.Errorf("invalid native designation slot"))
	}
	st, e := store.BindNativePassSlot567(context.Background(), plan, uint16(n))
	if e != nil {
		return reject(e)
	}
	// The verified native event object does not mutate binding on S681.
	// Send the authoritative profile first, then acknowledge the action.
	if e = syncNativeCharacterPassBound567(store, plan, send, log); e != nil {
		return true, e
	}
	if log != nil {
		log(map[string]any{"kind": "native_character_pass_bound", "event": id, "role": st.Role, "slot": n})
	}
	return true, send(1, 681, gamewire.CharacterPassReply567(681, req, 0))
}
