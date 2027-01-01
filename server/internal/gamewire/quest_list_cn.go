package gamewire

import (
	"bytes"
	"compress/zlib"
	"fmt"
)

// CN's completed quest list can contain hundreds of IDs after an F1 skip.
// Keep the ordinary small-list representation when zlib saves no space.
// Callers keep the uncompressed payload for diagnostics and replays.
func PackQuestListCN(kind byte, id uint16, body []byte) ([]byte, bool, error) {
	if kind != 0 || id != 342 || len(body) < 32 {
		return body, false, nil
	}
	return packCN(body)
}

// CN compresses ordinary results, armory snapshots and account display settings.
func PackNotificationCN(kind byte, id uint16, body []byte) ([]byte, bool, error) {
	if kind == 0 && (id == 13 && len(body) >= 3 && body[0] == 36 ||
		id == 35 && (len(body) == 373 || isConquestReward(body)) ||
		id == 2610 && len(body) == EquipmentArmorySize ||
		id == 2820 && len(body) == displaySnapshotSizeCN ||
		id == 2821 && len(body) == DungeonGuidePromptSize ||
		id == 2822 && len(body) == hotkeySnapshotSizeCN ||
		id == 2849 && len(body) == odysseyAccountSize) {
		return packCN(body)
	}
	// 冒险团/图鉴协议(C# Cn115ExplorerClub.SendAsync)对 >256 字节的包做 zlib
	// 压缩并置压缩标志;1395 概览 8349 字节不压缩会超过客户端单帧上限。
	// C# SendAsync 不分 category,1331(概览快照)与 2425(图鉴状态)同样是
	// category 0 通知且可能超过 256 字节,必须一并压缩。
	if len(body) > 256 && explorerClubOpcodeCN(kind, id) {
		return packCN(body)
	}
	return PackQuestListCN(kind, id, body)
}

// explorerClubOpcodeCN 判定一个包是否来自冒险团协议。C# 侧冒险团用
// 0/1 两种 category:1 为请求应答,0 为 1331(概览快照)与 2425(图鉴状态)
// 通知。2425 在 C# 同时被天界探索(Cn115SkyExploration, category 1)复用,
// 那条链路不走压缩,因此 2425 只对 category 0 生效。
func explorerClubOpcodeCN(kind byte, id uint16) bool {
	switch id {
	case 1395, 1406, 1468, 1469, 1470, 2139:
		return true
	case 1331, 2425:
		return kind == 0
	default:
		return false
	}
}

func packCN(body []byte) ([]byte, bool, error) {
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	if _, err := w.Write(body); err != nil {
		return nil, false, fmt.Errorf("write CN notification: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, false, err
	}
	if buf.Len() >= len(body) {
		return body, false, nil
	}
	return buf.Bytes(), true, nil
}

// In the CN game header, byte 15 identifies a zlib body.
func QuestListFrameCN(encoded []byte) []byte {
	return PackedNotificationFrameCN(342, encoded)
}

func PackedNotificationFrameCN(id uint16, encoded []byte) []byte {
	return PackedNotificationFrameKindCN(0, id, encoded)
}

// PackedNotificationFrameKindCN keeps the packet category (0 notification /
// 1 request reply) while setting the zlib flag at byte 15.
func PackedNotificationFrameKindCN(kind byte, id uint16, encoded []byte) []byte {
	frame := ServerFrame(kind, id, encoded)
	frame[15] = 1
	return frame
}
