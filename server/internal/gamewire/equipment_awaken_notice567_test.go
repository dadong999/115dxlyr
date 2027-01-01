package gamewire

import (
	"encoding/binary"
	"golang.org/x/text/encoding/simplifiedchinese"
	"testing"
)

func TestEquipmentAwakenFailureNotice567(t *testing.T) {
	text := "调适材料不足"
	b, e := AwakeningFailureNotice567(text)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := simplifiedchinese.GBK.NewDecoder().Bytes(b[5:])
	if e != nil || string(raw) != text || b[0] != 0 || int(binary.LittleEndian.Uint32(b[1:5])) != len(b)-5 {
		t.Fatal(b, e)
	}
	if _, e = AwakeningFailureNotice567(""); e == nil {
		t.Fatal("empty notice accepted")
	}
}
