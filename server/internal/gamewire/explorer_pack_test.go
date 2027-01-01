package gamewire

import (
	"bytes"
	"compress/zlib"
	"io"
	"testing"
)

func TestExplorerLargeRepliesCompressWithCategoryOne(t *testing.T) {
	body := make([]byte, 8349)
	for i := range body {
		body[i] = byte(i)
	}
	packed, ok, err := PackNotificationCN(1, 1395, body)
	if err != nil || !ok || len(packed) >= len(body) {
		t.Fatalf("1395 pack: ok=%v len=%d err=%v", ok, len(packed), err)
	}
	zr, err := zlib.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(zr)
	zr.Close()
	if err != nil || !bytes.Equal(plain, body) {
		t.Fatalf("1395 decompress mismatch: %v", err)
	}
	frame := PackedNotificationFrameKindCN(1, 1395, packed)
	if frame[0] != 1 || frame[15] != 1 {
		t.Fatalf("frame header kind=%d packed=%d", frame[0], frame[15])
	}
	// 小包保持不压缩。
	if _, small, err := PackNotificationCN(1, 1395, make([]byte, 16)); err != nil || small {
		t.Fatalf("small 1395 should stay raw: %v %v", small, err)
	}
	// 非冒险团 kind=1 不压缩。
	if _, other, err := PackNotificationCN(1, 4, make([]byte, 1024)); err != nil || other {
		t.Fatalf("other kind1 should stay raw: %v %v", other, err)
	}
}

// C# Cn115ExplorerClub.SendAsync 对 >256 字节的包一律 zlib 压缩,不区分
// category:1331(概览快照)与 2425(图鉴状态)走的是 category 0 通知,同样必须
// 压缩;2425 在 category 1 上是天界探索的应答,那条链路不压缩。
func TestExplorerNotificationsCompressWithCategoryZero(t *testing.T) {
	body := make([]byte, 8349)
	for i := range body {
		body[i] = byte(i)
	}
	for _, id := range []uint16{1331, 2425} {
		packed, ok, err := PackNotificationCN(0, id, body)
		if err != nil || !ok || len(packed) >= len(body) {
			t.Fatalf("%d kind0 pack: ok=%v len=%d err=%v", id, ok, len(packed), err)
		}
		zr, err := zlib.NewReader(bytes.NewReader(packed))
		if err != nil {
			t.Fatal(err)
		}
		plain, err := io.ReadAll(zr)
		zr.Close()
		if err != nil || !bytes.Equal(plain, body) {
			t.Fatalf("%d kind0 decompress mismatch: %v", id, err)
		}
		frame := PackedNotificationFrameKindCN(0, id, packed)
		if frame[0] != 0 || frame[15] != 1 {
			t.Fatalf("%d kind0 frame header kind=%d packed=%d", id, frame[0], frame[15])
		}
		if _, small, err := PackNotificationCN(0, id, make([]byte, 64)); err != nil || small {
			t.Fatalf("small %d kind0 should stay raw: %v %v", id, small, err)
		}
	}
	// 天界探索(category 1)的 2425 不能跟着冒险团一起压缩。
	if _, sky, err := PackNotificationCN(1, 2425, body); err != nil || sky {
		t.Fatalf("sky 2425 kind1 should stay raw: %v %v", sky, err)
	}
}
