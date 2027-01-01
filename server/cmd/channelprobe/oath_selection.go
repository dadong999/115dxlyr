package main

import (
	"context"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// A nil request refreshes slot 49 on login or equipment changes. The client
// sends unsolicited C2382 on ordinary gear refreshes too. Without a known
// worn oath, even a failure reply can trigger a spurious slot error.
func oathNodePackets(store *characters.Store, rules *catalog.OathSelections, role int64, request []byte) ([]gamewire.RaidPacket, error) {
	if store == nil || rules == nil || role <= 0 {
		return nil, nil
	}
	var change *characters.OathNodeSelection
	var parseErr error
	if request != nil {
		change, parseErr = gamewire.DecodeOathSelection(request)
	}
	choice, err := store.OathNode(context.Background(), role, rules, change)
	reinforce, rfErr := store.OathReinforceState567(context.Background(), role)
	if rfErr != nil {
		return nil, rfErr
	}
	if request == nil {
		if err != nil || choice == 0 {
			return nil, err
		}
		return []gamewire.RaidPacket{gamewire.OathSelectionSnapshotReinforced(choice, reinforce[:])}, nil
	}
	if err == nil && choice == 0 {
		return nil, nil
	}
	if err == nil {
		err = parseErr
	}
	if err != nil {
		return []gamewire.RaidPacket{gamewire.OathSelectionResult(false)}, err
	}
	return []gamewire.RaidPacket{gamewire.OathSelectionResult(true), gamewire.OathSelectionSnapshotReinforced(choice, reinforce[:])}, nil
}
