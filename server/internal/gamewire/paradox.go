package gamewire

import (
	"encoding/binary"
	"fmt"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
)

// ---------------------------------------------------------------------------
// 悖论迷宫 (labyrinth of paradox) 原生协议编解码 (C2393..C2400 与通知 2839/2840/
// 2842/2845/488)。对照 C# Cn115QuestAdventure 的 Paradox 分支与
// Cn110ParadoxNativeFollowupsR1747 / Cn110ParadoxBoardProjectionR1734。
// ---------------------------------------------------------------------------

// ParadoxStageTypeCode 对照 Cn110ParadoxBoardProjectionR1734.StageTypes。
func ParadoxStageTypeCode(name string) (byte, bool) {
	switch name {
	case "EMPTY":
		return 0, true
	case "MAIN":
		return 1, true
	case "BUFF":
		return 2, true
	case "RANDOM_EQUIPMENT":
		return 3, true
	case "RANDOM_CLUE":
		return 4, true
	case "EQUIPMENT_SELECT":
		return 5, true
	case "CLUE_SELECT":
		return 6, true
	case "EQUIPMENT_DROP":
		return 7, true
	case "CLUE_DROP":
		return 8, true
	case "BONUS":
		return 9, true
	case "LABYRINTH_PURSUIT":
		return 10, true
	case "LABYRINTH_ANNIHILATION":
		return 11, true
	case "MALEFICENTS":
		return 12, true
	case "HIGHER_COMPRESSED":
		return 13, true
	case "LEGION_COMPRESSED":
		return 14, true
	case "ANY":
		return 15, true
	}
	return 0, false
}

// ParadoxBoardProjection 组装 S2839 棋盘投影(226 字节)。
func ParadoxBoardProjection(selector byte, st characters.ParadoxState, mercenaryLevel byte) ([]byte, error) {
	if st.Region < 0 || st.Region > 255 || st.Preset < 0 || st.Preset > 65535 ||
		st.Visible&^int64(0x7ffffffff) != 0 || st.Cleared&^int64(0x7ffffffff) != 0 || st.Cleared&^st.Visible != 0 {
		return nil, fmt.Errorf("paradox board cannot be represented by S2839")
	}
	b := make([]byte, 226)
	b[0] = selector
	b[1] = byte(st.Region)
	binary.LittleEndian.PutUint16(b[2:4], uint16(1+(st.Region*257+st.Preset)%65535))
	binary.LittleEndian.PutUint16(b[4:6], uint16(st.Preset))
	for i := 0; i < catalog.ParadoxAreas; i++ {
		for j := 0; j < catalog.ParadoxCells; j++ {
			cell, ok := catalog.ParadoxCellAt(st.Region, st.Preset, i, j)
			if !ok {
				return nil, fmt.Errorf("paradox board cell missing")
			}
			code, ok := ParadoxStageTypeCode(cell.Type)
			if !ok {
				return nil, fmt.Errorf("unknown paradox stage type %q", cell.Type)
			}
			num := i*catalog.ParadoxCells + j
			bit := int64(1) << uint(num)
			state := int32(0)
			if st.Cleared&bit != 0 {
				state = 2
			} else if st.Visible&bit != 0 {
				state = 1
			}
			off := 6 + num*6
			binary.LittleEndian.PutUint32(b[off:off+4], uint32(state))
			b[off+4] = code
			b[off+5] = 1
		}
	}
	binary.LittleEndian.PutUint16(b[216:218], uint16(st.CenterTickets))
	binary.LittleEndian.PutUint16(b[218:220], uint16(st.SideTickets))
	binary.LittleEndian.PutUint16(b[220:222], uint16(st.DiscoveryTickets))
	b[222] = 0
	b[223] = 0
	b[224] = 3
	if mercenaryLevel < 1 {
		mercenaryLevel = 1
	}
	if mercenaryLevel > 11 {
		mercenaryLevel = 11
	}
	b[225] = mercenaryLevel
	return b, nil
}

// ParadoxRelicInfo 组装 N2840 圣物状态(9 字节)。
func ParadoxRelicInfo(held0, held1, held2, pending byte) []byte {
	b := make([]byte, 9)
	b[0] = held0
	b[2] = held1
	b[4] = held2
	b[6] = pending
	if pending <= 0 {
		b[8] = 4
	}
	return b
}

// ParadoxHuntInfo 组装 N2842 讨伐配额(16 字节,u32 在偏移 0)。
func ParadoxHuntInfo(quota uint32) []byte {
	b := make([]byte, 16)
	binary.LittleEndian.PutUint32(b[0:4], quota)
	return b
}

// ParadoxHuntReward 组装 N2843 讨伐奖励(1080 字节 = 90 条 12 字节)。
// 空槽位首字节写 4;有奖励时第 0 条写 [0, 0,0,0, u32 item, u16 count, ...]。
func ParadoxHuntReward(itemID uint32, count uint16) []byte {
	b := make([]byte, 1080)
	for i := 0; i < 90; i++ {
		b[i*12] = 4
	}
	if itemID != 0 && count > 0 {
		b[0] = 0
		binary.LittleEndian.PutUint32(b[4:8], itemID)
		binary.LittleEndian.PutUint16(b[8:10], count)
	}
	return b
}

// ParadoxDiscovery 组装 N2845 揭示结果(12 字节)。
func ParadoxDiscovery(area, cell byte) []byte {
	return []byte{1, 0, 0, 0, 0, area, cell, 0, 0, 0, 0, 0}
}

// ParadoxShortcutRegions 组装 N2845 快捷区域(12 字节):无书签时全 0。
func ParadoxShortcutRegions(currentRegion, bookmark int) []byte {
	b := make([]byte, 12)
	if bookmark >= 0 {
		if currentRegion < 0 {
			currentRegion = 0
		}
		if currentRegion > 255 {
			currentRegion = 255
		}
		if bookmark > 255 {
			bookmark = 255
		}
		b[0] = 1
		b[1] = byte(currentRegion)
		b[2] = byte(bookmark)
	}
	return b
}

// ParadoxInvestigationInfo 组装 C2394 调查信息应答(211 字节)。
// history 是同一页里其他区域的 (preset, visible, cleared) 历史;缺失区域按
// "位于当前区之前则视为已通关" 处理,与 C# 完全一致。
func ParadoxInvestigationInfo(page byte, currentRegion int, cleared int64, history map[int][3]int64) []byte {
	b := make([]byte, 211)
	b[0] = 1
	b[5] = page
	base := int(page) * 5
	for i := 0; i < 5; i++ {
		num := base + i
		off := 6 + i*41
		if num < 0 || num > 255 {
			b[off] = 0
			continue
		}
		b[off] = byte(num)
		hist, hasHist := history[num]
		visMask := int64(0)
		if hasHist {
			visMask = hist[1]
		} else if num == currentRegion {
			visMask = characters.ParadoxInitialVisible
		}
		clrMask := int64(0)
		if hasHist {
			clrMask = hist[2]
		} else if num == currentRegion {
			clrMask = cleared
		}
		if num < currentRegion {
			b[off+1] = 1
			if !hasHist {
				clrMask = characters.ParadoxInitialVisible
				visMask = clrMask
			}
		} else if num == currentRegion || hasHist {
			done := 0
			for j := 0; j < 5; j++ {
				if clrMask&(int64(1)<<uint(j*catalog.ParadoxCells+catalog.ParadoxCenter)) != 0 {
					done++
				}
			}
			if done > 0 {
				b[off+1] = 1
			}
		} else {
			continue
		}
		detail := 0
		for a := 0; a < 5 && detail < 13; a++ {
			for c := 0; c < 7 && detail < 13; c++ {
				bit := int64(1) << uint(a*catalog.ParadoxCells+c)
				var state byte
				if clrMask&bit != 0 {
					state = 2
				} else if c != catalog.ParadoxCenter && visMask&bit != 0 {
					state = 1
				}
				if state == 0 {
					continue
				}
				at := off + 2 + detail*3
				b[at] = byte(a)
				b[at+1] = byte(c)
				b[at+2] = state
				detail++
			}
		}
	}
	return b
}

// ParadoxEntryRequest 是 C2396 的 16 字节请求体(对照 Cn110ParadoxNativeEntryR1738)。
type ParadoxEntryRequest struct {
	Region int
	Row    int
	Column int
	Relics [3]byte
}

// ParseParadoxEntry 解析 C2396:优先网络序三元组,其次紧凑字节布局。
func ParseParadoxEntry(body []byte) (ParadoxEntryRequest, error) {
	var out ParadoxEntryRequest
	if len(body) != 16 {
		return out, fmt.Errorf("paradox native entry expects 16 bytes")
	}
	for _, v := range body[12:16] {
		if v != 0 {
			return out, fmt.Errorf("paradox native entry expects zero tail padding")
		}
	}
	compact := true
	for _, v := range body[7:12] {
		if v != 0 {
			compact = false
			break
		}
	}
	if compact {
		out = ParadoxEntryRequest{Region: int(body[1]), Row: int(body[2]), Column: int(body[3]),
			Relics: [3]byte{body[4], body[5], body[6]}}
		return out, nil
	}
	be := func(off int) int { return int(int32(binary.BigEndian.Uint32(body[off : off+4]))) }
	first, second, region := be(0), be(4), be(8)
	if body[0] == 0 && body[1] == 0 && region >= 0 && region < 256 {
		if second == 0 && body[2] < 5 && body[3] < 7 {
			return ParadoxEntryRequest{Region: region, Row: int(body[2]), Column: int(body[3])}, nil
		}
		if first >= 0 && first < 7 && second >= 0 && second < 5 {
			return ParadoxEntryRequest{Region: region, Row: second, Column: first}, nil
		}
	}
	out = ParadoxEntryRequest{Region: int(body[1]), Row: int(body[2]), Column: int(body[3]),
		Relics: [3]byte{body[4], body[5], body[6]}}
	return out, nil
}

// ParseParadoxDiscover 解析 C2395:8 字节与 16 字节两种布局。
func ParseParadoxDiscover(body []byte) (selector byte, area, cell int) {
	if len(body) == 8 {
		return 0, int(body[2]), int(body[3])
	}
	if len(body) >= 3 {
		return body[0], int(body[1]), int(body[2])
	}
	return 0, -1, -1
}

// ParadoxBoardOpenSelector 解析 C2393 的请求地区字节。
func ParadoxBoardOpenSelector(body []byte) byte {
	if len(body) == 8 {
		if body[1] != 0 {
			return 1
		}
		return 0
	}
	if len(body) == 0 {
		return 0
	}
	return body[0]
}

// ParadoxForRefresh 对照 Cn110ParadoxSelectorR1789.ForRefresh。
func ParadoxForRefresh(body []byte, durableRegion int) byte {
	if durableRegion < 0 || durableRegion >= 255 {
		durableRegion = 0
	}
	want := byte(durableRegion + 1)
	if len(body) == 0 {
		return want
	}
	if len(body) >= 2 && body[1] == want {
		return body[1]
	}
	if body[0] != want {
		return want
	}
	return body[0]
}

// ParadoxRelicSlot 解析 C2398 与 C2399 的 8/16 字节请求里的模式字节。
func ParadoxRelicSlot(body []byte) byte {
	if len(body) >= 2 {
		return body[1]
	}
	if len(body) == 1 {
		return body[0]
	}
	return 0
}
