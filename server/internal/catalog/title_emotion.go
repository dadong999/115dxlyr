package catalog

import (
	"dnflocal/internal/pvf"
	"sort"
	"strings"
)

// TitleEmotionRewards 对照 C# Cn115TitleEmotionRewards:
// 解析 PVF etc/titlebook.etc,得到「称号簿收藏任务 → 奖励心情」的完整映射。
//   - [title collection info] <category> <size> ... 描述每个分类下各 slot 的称号任务
//     (flag -1 = 空槽 2 个整数;flag 0 = [slot][0][questId][1][rewardValue] 5 个整数,
//     slot 属于 10 个一组的 UI 块);
//   - [section] <category> ... 用 [section icon](/[section name]) 分块,每块里的
//     [give emotion] 给出该块奖励的心情。
// 两边按 category 与块号对齐后得到 quest → emotion。
type TitleEmotionRewards struct {
	questToEmotion map[int]int
	quests         []int
	emotions       []uint16
}

// EmptyTitleEmotionRewards 返回空映射。
func EmptyTitleEmotionRewards() *TitleEmotionRewards {
	return &TitleEmotionRewards{questToEmotion: map[int]int{}}
}

func (r *TitleEmotionRewards) Count() int {
	if r == nil {
		return 0
	}
	return len(r.questToEmotion)
}

// QuestIDs 返回全部有奖励心情的称号任务 ID(升序)。
func (r *TitleEmotionRewards) QuestIDs() []int {
	if r == nil {
		return nil
	}
	return append([]int(nil), r.quests...)
}

// Emotions 返回全部奖励心情(去重升序)。
func (r *TitleEmotionRewards) Emotions() []uint16 {
	if r == nil {
		return nil
	}
	return append([]uint16(nil), r.emotions...)
}

// EmotionOf 返回指定称号任务奖励的心情。
func (r *TitleEmotionRewards) EmotionOf(quest int) (int, bool) {
	if r == nil {
		return 0, false
	}
	v, ok := r.questToEmotion[quest]
	return v, ok
}

func titleBookLabel(t pvf.Token) string {
	if t.Type != 3 {
		return ""
	}
	s := strings.TrimSpace(t.Text)
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") && len(s) >= 2 {
		return strings.ToLower(strings.TrimSpace(s[1 : len(s)-1]))
	}
	return ""
}

func titleBookCategory(t pvf.Token) string {
	s := strings.TrimSpace(strings.Trim(t.Text, "`"))
	return strings.ToLower(s)
}

func titleBookBlockEnd(tokens []pvf.Token, start int, endLabel string) int {
	for i := start; i < len(tokens); i++ {
		if titleBookLabel(tokens[i]) == endLabel {
			return i
		}
	}
	return len(tokens)
}

// LoadTitleEmotionRewards 从 PVF 归档解析 etc/titlebook.etc。
func LoadTitleEmotionRewards(a *pvf.Archive) (*TitleEmotionRewards, error) {
	out := EmptyTitleEmotionRewards()
	if a == nil {
		return out, nil
	}
	tokens, err := a.Tokens("etc/titlebook.etc")
	if err != nil {
		return out, err
	}
	return ParseTitleEmotionRewards(tokens), nil
}

// ParseTitleEmotionRewards 解析 titlebook.etc 的 token 序列。
func ParseTitleEmotionRewards(tokens []pvf.Token) *TitleEmotionRewards {
	collectionBlocks := map[string]map[int][]int{}
	sectionEmotions := map[string][]int{}
	i := 0
	for i < len(tokens) {
		label := titleBookLabel(tokens[i])
		if label == "title collection info" {
			end := titleBookBlockEnd(tokens, i+1, "/title collection info")
			parseTitleCollection(tokens, i+1, end, collectionBlocks)
			i = end + 1
			continue
		}
		if label == "section" {
			end := titleBookBlockEnd(tokens, i+1, "/section")
			parseTitleSection(tokens, i+1, end, sectionEmotions)
			i = end + 1
			continue
		}
		i++
	}
	m := map[int]int{}
	for category, blocks := range collectionBlocks {
		emotions, ok := sectionEmotions[category]
		if !ok {
			continue
		}
		keys := make([]int, 0, len(blocks))
		for k := range blocks {
			keys = append(keys, k)
		}
		sort.Ints(keys)
		if len(keys) == 0 || len(keys) != len(emotions) {
			continue
		}
		for b, key := range keys {
			emotion := emotions[b]
			if emotion <= 0 {
				continue
			}
			for _, quest := range blocks[key] {
				if quest >= 1 && quest <= 65534 {
					m[quest] = emotion
				}
			}
		}
	}
	r := &TitleEmotionRewards{questToEmotion: m}
	for quest := range m {
		r.quests = append(r.quests, quest)
	}
	sort.Ints(r.quests)
	seen := map[uint16]bool{}
	for _, emotion := range m {
		if emotion > 0 && emotion <= 65535 {
			v := uint16(emotion)
			if !seen[v] {
				seen[v] = true
				r.emotions = append(r.emotions, v)
			}
		}
	}
	sort.Slice(r.emotions, func(a, b int) bool { return r.emotions[a] < r.emotions[b] })
	return r
}

func parseTitleCollection(tokens []pvf.Token, start, end int, output map[string]map[int][]int) {
	if start+1 >= end || tokens[start].Type != 6 || tokens[start+1].Type != 0 {
		return
	}
	category := titleBookCategory(tokens[start])
	if category == "" {
		return
	}
	size := int(tokens[start+1].Value)
	if size <= 0 {
		return
	}
	ints := make([]int, 0, end-start)
	for i := start + 2; i < end; i++ {
		if tokens[i].Type == 0 {
			ints = append(ints, int(tokens[i].Value))
		}
	}
	blocks := map[int][]int{}
	k := 0
	for k+1 < len(ints) {
		slot, flag := ints[k], ints[k+1]
		if slot < 0 || slot >= size {
			break
		}
		if flag == -1 {
			k += 2
			continue
		}
		if flag == 0 {
			if k+4 >= len(ints) || ints[k+3] != 1 {
				break
			}
			addTitleCollectionSlot(blocks, slot, ints[k+2])
			k += 5
			continue
		}
		break
	}
	if len(blocks) > 0 {
		output[category] = blocks
	}
}

func addTitleCollectionSlot(blocks map[int][]int, slot, quest int) {
	if slot < 0 || quest < 1000 {
		return
	}
	block := slot / 10
	for _, existing := range blocks[block] {
		if existing == quest {
			return
		}
	}
	blocks[block] = append(blocks[block], quest)
}

func parseTitleSection(tokens []pvf.Token, start, end int, output map[string][]int) {
	if start >= end || tokens[start].Type != 6 {
		return
	}
	category := titleBookCategory(tokens[start])
	if category == "" {
		return
	}
	find := func(label string) []int {
		var out []int
		for i := start + 1; i < end; i++ {
			if titleBookLabel(tokens[i]) == label {
				out = append(out, i)
			}
		}
		return out
	}
	delims := find("section icon")
	if len(delims) == 0 {
		delims = find("section name")
	}
	if len(delims) == 0 {
		return
	}
	emotions := make([]int, 0, len(delims))
	for e := range delims {
		chunkStart := delims[e]
		chunkEnd := end
		if e+1 < len(delims) {
			chunkEnd = delims[e+1]
		}
		emotion := 0
		for i := chunkStart; i < chunkEnd; i++ {
			if titleBookLabel(tokens[i]) == "give emotion" {
				if i+1 < chunkEnd && tokens[i+1].Type == 0 {
					emotion = int(tokens[i+1].Value)
				}
				break
			}
		}
		emotions = append(emotions, emotion)
	}
	output[category] = emotions
}
