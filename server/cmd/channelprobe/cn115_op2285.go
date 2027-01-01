package main

import (
	"encoding/binary"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115ProtoMaybe(2285, compatOp2285ConquestStart) }

func compatConquestUnsupportedStart(env compatOpEnv) bool {
	if len(env.plain) < 8 || len(env.plain) > 16 {
		return false
	}
	content := binary.LittleEndian.Uint64(env.plain)
	return content == 30 || content == 33 || content == 40
}

func compatOp2285ConquestStart(env compatOpEnv) (bool, error) {
	// The CN115 conquest start carries a 64-bit content id. Contents 30
	// (Dream Tower), 33 (World Boss) and 40 (Ember) have no Go run yet;
	// answer with the native start failure so the client shows a clean
	// message. Other contents fall through to the channel conquest flow.
	if compatConquestUnsupportedStart(env) {
		return true, env.send(1, 2285, gamewire.ConquestStartReply(false, 67))
	}
	return false, nil
}
