package gamewire

import (
	"encoding/binary"
	"fmt"
)

// 56.7.15 客户端设置组 5(character_dungeon_setting)与"玩法信息"/Oculus 指引图
// 开关。布局对照 C# DungeonGuidesCn115 / ClientSettingsCn115。
const (
	DungeonGuideCapacity   = 175
	DungeonGuidePromptSize = 5121
)

type DungeonSettingCN struct {
	Key   uint16
	Value uint16
}

// ParseDungeonGuideSettingsCN 解析 C2S 2377 scope=0 group=5。
func ParseDungeonGuideSettingsCN(body []byte) ([]DungeonSettingCN, error) {
	if len(body) < 8 || len(body)%8 != 0 {
		return nil, fmt.Errorf("unsupported dungeon settings size %d", len(body))
	}
	if body[1] != 0 || body[2] != 5 {
		return nil, fmt.Errorf("unexpected dungeon settings scope %d group %d", body[1], body[2])
	}
	count := binary.LittleEndian.Uint32(body[4:8])
	if count == 0 || count > (uint32(len(body))-8)/4 || count > DungeonGuideCapacity {
		return nil, fmt.Errorf("invalid dungeon settings count %d", count)
	}
	expected := (8 + int(count)*4 + 7) &^ 7
	if len(body) != expected {
		return nil, fmt.Errorf("dungeon settings size %d does not match count %d", len(body), count)
	}
	end := 8 + int(count)*4
	for _, v := range body[end:] {
		if v != 0 {
			return nil, fmt.Errorf("unknown dungeon settings padding")
		}
	}
	entries := make([]DungeonSettingCN, 0, count)
	seen := map[uint16]bool{}
	for pos := 8; pos < end; pos += 4 {
		key := binary.LittleEndian.Uint16(body[pos:])
		value := binary.LittleEndian.Uint16(body[pos+2:])
		if key >= DungeonGuideCapacity || seen[key] {
			return nil, fmt.Errorf("invalid or duplicate dungeon setting key %d", key)
		}
		seen[key] = true
		entries = append(entries, DungeonSettingCN{Key: key, Value: value})
	}
	return entries, nil
}

// DungeonGuidesSavedCN 是 C2S 2377 组 5 的应答:17 字节头 + 每行 6 字节(键、值、
// 尾字节 3)+ 5 字节 0 尾,按 8 字节对齐。scope 回显 0,byte9=0,byte10=1。
func DungeonGuidesSavedCN(body []byte) ([]byte, error) {
	entries, err := ParseDungeonGuideSettingsCN(body)
	if err != nil {
		return nil, err
	}
	n := len(entries)
	reply := make([]byte, (17+n*6+5+7)&^7)
	reply[0], reply[1], reply[2] = 1, 0, 5
	reply[10] = 1
	binary.LittleEndian.PutUint32(reply[13:17], uint32(n))
	for i, e := range entries {
		row := reply[17+i*6:]
		binary.LittleEndian.PutUint16(row[0:2], e.Key)
		binary.LittleEndian.PutUint16(row[2:4], e.Value)
		row[5] = 3
	}
	return reply, nil
}

// DungeonGuidesRestoreCN 是角色选中后 S2C 2821 的解压前内容(5121 字节)。
func DungeonGuidesRestoreCN(entries []DungeonSettingCN) ([]byte, error) {
	if len(entries) > DungeonGuideCapacity {
		return nil, fmt.Errorf("too many dungeon settings")
	}
	body := make([]byte, DungeonGuidePromptSize)
	binary.LittleEndian.PutUint16(body[1:3], 1)
	body[3], body[4] = 5, 1
	if len(entries) != 0 {
		body[5] = 1
	}
	for i := 7; i < 357; i++ {
		body[i] = 0xff
	}
	seen := map[uint16]bool{}
	for _, e := range entries {
		if e.Key >= DungeonGuideCapacity || seen[e.Key] {
			return nil, fmt.Errorf("invalid or duplicate dungeon setting key %d", e.Key)
		}
		seen[e.Key] = true
		binary.LittleEndian.PutUint16(body[7+int(e.Key)*2:], e.Value)
		body[357+int(e.Key)] = 1
	}
	return body, nil
}

// CharacterOptionsRestoreGroups 为 2821 末尾追加的角色选项分组:18(容量 6)、
// 19/20(容量 128),与 C# CharacterOptionsCn115.AppendToDungeonSettings 一致。
type CharacterOptionGroupCN struct {
	Group   byte
	Entries []DungeonSettingCN
}

func CharacterOptionsCapacityCN(group byte) (int, bool) {
	switch group {
	case 18:
		return 6, true
	case 19, 20:
		return 128, true
	default:
		return 0, false
	}
}

// ParseCharacterOptionsCN 解析 C2S 2377 scope=0 group 18/19/20。
func ParseCharacterOptionsCN(body []byte) (byte, []DungeonSettingCN, error) {
	if len(body) < 8 || len(body)%8 != 0 || body[1] != 0 {
		return 0, nil, fmt.Errorf("unsupported character options size %d", len(body))
	}
	group := body[2]
	capacity, ok := CharacterOptionsCapacityCN(group)
	if !ok {
		return 0, nil, fmt.Errorf("unsupported character options group %d", group)
	}
	count := binary.LittleEndian.Uint32(body[4:8])
	if count > uint32(capacity) || len(body) != (8+int(count)*4+7)&^7 {
		return 0, nil, fmt.Errorf("invalid character options count %d", count)
	}
	end := 8 + int(count)*4
	for _, v := range body[end:] {
		if v != 0 {
			return 0, nil, fmt.Errorf("unknown character options padding")
		}
	}
	entries := make([]DungeonSettingCN, 0, count)
	seen := map[uint16]bool{}
	for pos := 8; pos < end; pos += 4 {
		key := binary.LittleEndian.Uint16(body[pos:])
		value := binary.LittleEndian.Uint16(body[pos+2:])
		if int(key) >= capacity || seen[key] {
			return 0, nil, fmt.Errorf("invalid or duplicate character option key %d", key)
		}
		seen[key] = true
		entries = append(entries, DungeonSettingCN{Key: key, Value: value})
	}
	return group, entries, nil
}

// AppendCharacterOptionsCN 对应 C# CharacterOptionsCn115.AppendToDungeonSettings:
// 2821 基础块版本号改为 4,并在偏移 532 起依次写入 18/19/20 三组(每项 2 字节值、
// 末尾 1 字节存在位,值区默认 0xff)。
func AppendCharacterOptionsCN(body []byte, groups []CharacterOptionGroupCN) ([]byte, error) {
	if len(body) != DungeonGuidePromptSize || binary.LittleEndian.Uint16(body[1:3]) != 1 || body[3] != 5 || len(groups) != 3 {
		return nil, fmt.Errorf("invalid dungeon guide restore base")
	}
	ordered := make([]CharacterOptionGroupCN, 3)
	seenGroups := map[byte]bool{}
	for _, g := range groups {
		capacity, ok := CharacterOptionsCapacityCN(g.Group)
		if !ok || seenGroups[g.Group] || len(g.Entries) > capacity || g.Group < 18 || g.Group > 20 || int(g.Group)-18 > 2 {
			return nil, fmt.Errorf("invalid character options group %d", g.Group)
		}
		seenGroups[g.Group] = true
		seenKeys := map[uint16]bool{}
		for _, e := range g.Entries {
			if int(e.Key) >= capacity || seenKeys[e.Key] {
				return nil, fmt.Errorf("invalid or duplicate character option key %d", e.Key)
			}
			seenKeys[e.Key] = true
		}
		ordered[g.Group-18] = g
	}
	if !seenGroups[18] || !seenGroups[19] || !seenGroups[20] {
		return nil, fmt.Errorf("missing character options group")
	}
	out := append([]byte(nil), body...)
	binary.LittleEndian.PutUint16(out[1:3], 4)
	offset := 532
	for _, g := range ordered {
		capacity, _ := CharacterOptionsCapacityCN(g.Group)
		if offset+4+capacity*3 > len(out) {
			return nil, fmt.Errorf("character options overflow")
		}
		out[offset] = g.Group
		if g.Group != 18 {
			out[offset+1] = 1
		} else {
			out[offset+1] = 3
		}
		if len(g.Entries) != 0 {
			out[offset+2] = 1
		} else {
			out[offset+2] = 0
		}
		out[offset+3] = 0
		for i := 0; i < capacity*2; i++ {
			out[offset+4+i] = 0xff
		}
		for _, e := range g.Entries {
			binary.LittleEndian.PutUint16(out[offset+4+int(e.Key)*2:], e.Value)
			out[offset+4+capacity*2+int(e.Key)] = 1
		}
		offset += 4 + capacity*3
	}
	return out, nil
}

// ParseOculusImageCN 解析 C2S 1774(奥库鲁斯/玩法信息指引图隐藏开关)。
func ParseOculusImageCN(body []byte) (bool, error) {
	if len(body) != 8 || body[1] > 1 {
		return false, fmt.Errorf("invalid oculus guide-image request")
	}
	for _, v := range body[2:] {
		if v != 0 {
			return false, fmt.Errorf("invalid oculus guide-image padding")
		}
	}
	return body[1] != 0, nil
}
