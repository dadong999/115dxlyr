package main

import (
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
	"fmt"
	"time"
)

// withSelectionStateSnapshots injects the three CN 115 selection snapshots that
// the reference select-character handler sends:
//   - NOTI1370 story digest accepted level immediately after the selection reply;
//   - NOTI2310 synopsis read set after the entry plan;
//   - NOTI426 UI guide completed set after the synopsis snapshot.
func withSelectionStateSnapshots(plan []entryPacket, storyDigestLevel uint32, synopsisIDs []int32, completedGuides []byte) ([]entryPacket, error) {
	storyBody := gamewire.StoryDigestSnapshot(storyDigestLevel)
	synopsisBody, err := gamewire.SynopsisSnapshot(synopsisIDs)
	if err != nil {
		return nil, fmt.Errorf("build synopsis snapshot: %w", err)
	}
	uiGuideBody, err := gamewire.BuildUiGuideSnapshot(completedGuides, gamewire.DefaultUiGuideTrailer())
	if err != nil {
		return nil, fmt.Errorf("build ui guide snapshot: %w", err)
	}
	out := make([]entryPacket, 0, len(plan)+3)
	insertedStory := false
	for _, p := range plan {
		out = append(out, p)
		if p.Name == "selection" && p.Kind == 1 && p.ID == 4 {
			out = append(out, entryPacket{
				Name: "story_digest_snapshot",
				Kind: 0,
				ID:   gamewire.StoryDigestNotificationOpcode,
				Body: storyBody,
			})
			insertedStory = true
		}
	}
	if !insertedStory {
		return nil, fmt.Errorf("entry plan missing selection packet")
	}
	out = append(out,
		entryPacket{
			Name: "synopsis_snapshot",
			Kind: 0,
			ID:   gamewire.SynopsisNotificationOpcode,
			Body: synopsisBody,
		},
		entryPacket{
			Name: "ui_guide_snapshot",
			Kind: 0,
			ID:   gamewire.UiGuideNotificationOpcode,
			Body: uiGuideBody,
		},
	)
	return out, nil
}

// deferSelectionUIGuide567 preserves the completed guide bytes but relocates
// their notification to the real selection armory initialization boundary.
// The C# reference sends N2610 before N426; sending N426 before a feature's
// initialization risks its UI recreating an already-completed guide.
func deferSelectionUIGuide567(plan []entryPacket, enabled bool) ([]entryPacket, *entryPacket) {
	if !enabled {
		return plan, nil
	}
	for i, p := range plan {
		if p.Name == "ui_guide_snapshot" && p.Kind == 0 && p.ID == gamewire.UiGuideNotificationOpcode {
			out := make([]entryPacket, 0, len(plan)-1)
			out = append(out, plan[:i]...)
			out = append(out, plan[i+1:]...)
			return out, &p
		}
	}
	return plan, nil
}

// The real selection transport uses this order; never advertise a completed
// UI state after a failed armory initialization or send N426 twice.
func sendSelectionArmoryThenGuide567(armory func() bool, guide *entryPacket, sendGuide func(entryPacket) bool) bool {
	if armory != nil && !armory() {
		return false
	}
	return guide == nil || sendGuide(*guide)
}

// Exact mature 56.7.15 selection order follows the original C# handler:
// S4, owned inventory/armory, synopsis and UI guide, then town actor.
// ScenarioGuide native gate checks guide65 before the current actor is
// presented. A late correct N426 cannot close an already-open guide.
func deferSelectionReadState567(plan []entryPacket) ([]entryPacket, []entryPacket, error) {
	initial := make([]entryPacket, 0, len(plan))
	var synopsis, guide *entryPacket
	selected, actor := false, false
	for _, p := range plan {
		q := p
		switch {
		case p.Name == "selection" && p.Kind == 1 && p.ID == 4:
			selected = true
		case p.Name == "actor_basic" && p.Kind == 0 && p.ID == 2:
			if !selected {
				return nil, nil, fmt.Errorf("actor before selection")
			}
			actor = true
		case p.Name == "synopsis_snapshot" && p.Kind == 0 && p.ID == gamewire.SynopsisNotificationOpcode:
			if synopsis != nil {
				return nil, nil, fmt.Errorf("duplicate synopsis snapshot")
			}
			synopsis = &q
			continue
		case p.Name == "ui_guide_snapshot" && p.Kind == 0 && p.ID == gamewire.UiGuideNotificationOpcode:
			if guide != nil {
				return nil, nil, fmt.Errorf("duplicate UI guide snapshot")
			}
			guide = &q
			continue
		}
		initial = append(initial, p)
	}
	if !selected || !actor || synopsis == nil || guide == nil {
		return nil, nil, fmt.Errorf("incomplete mature selection snapshot plan")
	}
	return initial, []entryPacket{*synopsis, *guide}, nil
}

// Both N13 shapes are the same valid native inventory records already
// emitted by refreshWorn; no source link packet is advanced here.
func matureSelectionBags567(items []characters.Item, gold uint32) []entryPacket {
	return []entryPacket{{"selection_main_bag", 0, 13, gamewire.MainInventorySnapshot(items, gold)}, avatarInventorySnapshotCN(items)}
}

// Register only the real physical weapon after mode1, not a skin or a
// complete avatar list while the client is still initializing. No weapon
// means no packet; the genuine absence warning must remain possible.
func matureSelectionWeapon567(items []characters.Item) (entryPacket, bool) {
	for _, row := range spaceRowsFor(items, 3) {
		if binary.LittleEndian.Uint16(row.Record[:2]) == 12 && binary.LittleEndian.Uint32(row.Record[2:6]) != 0 && !row.TableTypeAtMostEleven {
			return entryPacket{"selection_real_weapon_registered", 0, 14, gamewire.SpaceItemUpdate(3, []gamewire.SpaceRow{row})}, true
		}
	}
	return entryPacket{}, false
}

// Mature role initialization separates actor construction from the physical
// weapon registration and native N124 play-guide check. Stage43 observed the
// actor first created ~167ms after mode1 send, with primary slot12 null until
// ~230ms later. N14 skips its registration if the actor is not yet present.
// No fabricated item or suppressed guide; no delay for unarmed/new roles.
func matureSelectionHold567(sentAt, now time.Time, minimum time.Duration) time.Duration {
	if sentAt.IsZero() || minimum <= 0 {
		return 0
	}
	elapsed := now.Sub(sentAt)
	if elapsed < 0 {
		return minimum
	}
	if elapsed >= minimum {
		return 0
	}
	return minimum - elapsed
}

const (
	matureSelectionActorRegistration567  = 300 * time.Millisecond
	matureSelectionWeaponRegistration567 = 100 * time.Millisecond
)

func validSupplementalInventory567(space byte, body []byte) bool {
	if len(body) < 3 || body[0] != space {
		return false
	}
	if space == 47 {
		// OddInventorySnapshot has no vault capacity. An empty inventory
		// is exactly {47, 0, 0} and must still clear the prior role's rows.
		rows := int(binary.LittleEndian.Uint16(body[1:3]))
		return len(body) == 3+rows*len(gamewire.ItemRecord{})
	}
	return len(body) >= 5 // vault space, capacity and row count
}

// N13 always dispatches the native play-guide CHANGE_ITEM event, including
// vault and odd inventory spaces. Stage44 captured rule 5 queued between
// mode0 actor registration and mode1 physical weapon registration, before
// either N14 or N124. Send the same authoritative supplemental bags before
// the first actor, matching the reference C# selection order.
func deferSelectionSupplementalInventory567(plan []entryPacket) ([]entryPacket, []entryPacket, error) {
	wanted := map[string]byte{"personal_vault_initialized": 2, "second_vault_initialized": 49, "odd_inventory_restored": 47}
	seen := map[string]bool{}
	before := make([]entryPacket, 0, 3)
	rest := make([]entryPacket, 0, len(plan))
	actorBasic := false
	actorDetail := false
	for _, p := range plan {
		if p.Name == "actor_basic" && p.Kind == 0 && p.ID == 2 {
			actorBasic = true
		}
		if p.Name == "actor_detail" && p.Kind == 0 && p.ID == 2 {
			actorDetail = true
		}
		if space, ok := wanted[p.Name]; ok {
			if seen[p.Name] || p.Kind != 0 || p.ID != 13 || !validSupplementalInventory567(space, p.Body) {
				return nil, nil, fmt.Errorf("invalid supplemental selection inventory %s", p.Name)
			}
			seen[p.Name] = true
			// Only extract the established initial snapshot that sits within
			// the mode0/mode1 gap. Other contexts remain untouched.
			if actorBasic && !actorDetail {
				before = append(before, p)
				continue
			}
		}
		rest = append(rest, p)
	}
	return rest, before, nil
}
