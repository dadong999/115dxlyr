package gamewire

import (
	"bytes"
	"testing"
)

func TestLoginAndInteractAckCN(t *testing.T) {
	reply, ok := LoginAck1499([]byte{0x01, 0x00, 0x01, 0x00, 0xaa})
	if !ok || len(reply) != 8 || reply[0] != 1 || reply[1] != 0x01 || reply[2] != 0x00 || !bytes.Equal(reply[3:], make([]byte, 5)) {
		t.Fatalf("1499 reply = %x ok=%v", reply, ok)
	}
	if _, ok = LoginAck1499([]byte{0x01}); ok {
		t.Fatal("short 1499 body accepted")
	}
	reply, ok = InteractAck2251([]byte{0x78, 0x56, 0x34, 0x12, 0xff})
	if !ok || len(reply) != 8 || reply[0] != 1 || !bytes.Equal(reply[1:5], []byte{0x78, 0x56, 0x34, 0x12}) || reply[5] != 1 || reply[6] != 0 || reply[7] != 0 {
		t.Fatalf("2251 reply = %x ok=%v", reply, ok)
	}
	if _, ok = InteractAck2251([]byte{1, 2, 3}); ok {
		t.Fatal("short 2251 body accepted")
	}
}
