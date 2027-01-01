package main

import (
	"bytes"
	"slices"

	"dnflocal/internal/tutorial"
)

// This is the actual 56.7 five-board result Exit sequence: C2501 with
// zero value leaves the result screen; C72 01 02 01 requests town. The
// native C72 receipt has already been sent. Do not also send a C42 receipt
// for a command which did not occur. This rule is NOT for abandonment,
// endless mode, older clients, or a different role/scene.
func destiny3SettledExit567(login567 bool, r *destiny3Run, scene *tutorial.Session, role int64, body []byte) bool {
	return login567 && r != nil && r.scene == scene && role > 0 && inDestiny3(scene, role) && scene.Loaded && r.finished && r.completed == len(r.boards) && r.continuation == destiny3Leaving && bytes.Equal(body, []byte{1, 2, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
}

// The normal return builder retains the authoritative destination, fatigue,
// placement and user state. Only remove the unsolicited abandonment ACK.
func destiny3ReturnPackets567(packets []entryPacket, settledExit bool) []entryPacket {
	if !settledExit {
		return packets
	}
	return slices.DeleteFunc(slices.Clone(packets), func(p entryPacket) bool { return p.Kind == 1 && p.ID == 42 })
}
