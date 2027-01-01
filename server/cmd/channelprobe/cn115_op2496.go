package main

import (
	"encoding/binary"
)

func init() { registerCn115Proto(2496, cn115PlatformHandshake) }

// cn115PlatformAckValue mirrors config.Game.Cn115PlatformAckValue
// (server.example.json ships 1).
var cn115PlatformAckValue uint64 = 1

// cn115PlatformHandshake mirrors PlatformHandshakeHandler (C2496): a 9-byte
// acknowledgement carrying the configured u64 value. C# only answers when the
// encrypted body is a whole number of 16-byte blocks.
func cn115PlatformHandshake(env compatOpEnv) error {
	if len(env.raw) <= 13 || (len(env.raw)-13)%16 != 0 {
		return nil
	}
	body := make([]byte, 9)
	body[0] = 1
	binary.LittleEndian.PutUint64(body[1:], cn115PlatformAckValue)
	env.log("cn115_platform_handshake", map[string]any{"ack": cn115PlatformAckValue})
	return env.send(1, 2496, body)
}
