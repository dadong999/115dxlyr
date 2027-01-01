package catalog

import (
	"fmt"
	"sort"
	"strings"

	"dnflocal/internal/pvf"
)

// ---------------------------------------------------------------------------
// 56.7.15 CN 115 晶块契约目录 (C# PvfCubeContractCatalog, 527/889)
// ---------------------------------------------------------------------------

const (
	cubeContractPath        = "etc/premiumserviceeffect.etc"
	cubeContractEquipIndex  = "list/equipment.lst"
	cubeContractServiceType = 97
)

type CubeContractChoice struct {
	Material   uint32
	Equipment  uint32
	Count      uint32
	IntervalMs int32
	DurationMs int32
}

type CubeContractCatalog struct {
	Choices             []CubeContractChoice
	SelectionCooldownMs int32
	DungeonChanges      int32
	byMaterial          map[uint32]CubeContractChoice
}

func (c *CubeContractCatalog) Find(material uint32) (CubeContractChoice, bool) {
	if c == nil {
		return CubeContractChoice{}, false
	}
	ch, ok := c.byMaterial[material]
	return ch, ok
}

// ImportCubeContractCatalog reads etc/premiumserviceeffect.etc [type] 97 and
// resolves each selectable equipment script for [consume item]/[cooltime]/[duration].
func ImportCubeContractCatalog(a *pvf.Archive) (*CubeContractCatalog, error) {
	if a == nil {
		return nil, fmt.Errorf("cube contract catalog requires a script source")
	}
	cells, err := a.Tokens(cubeContractPath)
	if err != nil {
		return nil, err
	}
	start := -1
	for i := 0; i+1 < len(cells); i++ {
		if cells[i].Type == 3 && cells[i].Text == "[type]" && cells[i+1].Type == 0 && cells[i+1].Value == cubeContractServiceType {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("cube contract: no CN cube contract service")
	}
	end := -1
	for i := start + 1; i < len(cells); i++ {
		if cells[i].Type == 3 && cells[i].Text == "[/premium service]" {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, fmt.Errorf("cube contract: unclosed service block")
	}
	block := cells[start:end]
	cooldown := firstIntAfterLabel(block, "[cooldown time]", -1)
	changes := firstIntAfterLabel(block, "[changable count at dungeon module]", -1)
	if cooldown < 0 || changes < 0 {
		return nil, fmt.Errorf("cube contract: missing cooldown/change limits")
	}
	list := intsAfterLabel(block, "[add selectAble equipment list]")
	if len(list) == 0 || len(list)%2 != 0 || len(list) > 510 {
		return nil, fmt.Errorf("cube contract: invalid selectable equipment list")
	}
	eqCells, err := a.Tokens(cubeContractEquipIndex)
	if err != nil {
		return nil, err
	}
	eqPaths, err := IndexedPaths(eqCells)
	if err != nil {
		return nil, err
	}
	byMaterial := map[uint32]CubeContractChoice{}
	for i := 0; i < len(list); i += 2 {
		material := uint32(list[i])
		equipment := uint32(list[i+1])
		path, ok := eqPaths[equipment]
		if !ok || path == "" {
			return nil, fmt.Errorf("cube contract: missing effect equipment %d", equipment)
		}
		script, err := ReadScript(a, path)
		if err != nil {
			return nil, fmt.Errorf("cube contract: read equipment %d: %w", equipment, err)
		}
		consume := section(script.Cells, "[consume item]")
		if len(consume) != 2 || consume[0].Type != 0 || consume[1].Type != 0 || uint32(consume[0].Value) != material {
			return nil, fmt.Errorf("cube contract: equipment %d consume item mismatch", equipment)
		}
		count := uint32(consume[1].Value)
		interval := firstIntAfterLabel(script.Cells, "[cooltime]", -1)
		duration := firstIntAfterLabel(script.Cells, "[duration]", -1)
		if count == 0 || interval <= 0 || duration <= 0 {
			return nil, fmt.Errorf("cube contract: invalid effect %d", equipment)
		}
		if _, dup := byMaterial[material]; dup {
			return nil, fmt.Errorf("cube contract: duplicate material %d", material)
		}
		byMaterial[material] = CubeContractChoice{Material: material, Equipment: equipment, Count: count, IntervalMs: interval, DurationMs: duration}
	}
	out := &CubeContractCatalog{SelectionCooldownMs: cooldown, DungeonChanges: changes, byMaterial: byMaterial}
	for _, ch := range byMaterial {
		out.Choices = append(out.Choices, ch)
	}
	sort.Slice(out.Choices, func(i, j int) bool { return out.Choices[i].Material < out.Choices[j].Material })
	return out, nil
}

// ---------------------------------------------------------------------------
// 56.7.15 CN 115 NPC 好感目录 (C# PvfNpcFavorCatalog, 806/733)
// ---------------------------------------------------------------------------

const (
	npcFavorPath  = "etc/npcfavorsystem.etc"
	npcListPath   = "list/npc.lst"
	npcFavorColor = "[npc color map]"
)

type NpcFavorGift struct {
	Count uint32
	Min   int32
	Max   int32
}

type NpcFavorNPC struct {
	ID         uint32
	Thresholds []int32
}

func (n *NpcFavorNPC) Maximum() int32 {
	if len(n.Thresholds) == 0 {
		return 0
	}
	return n.Thresholds[len(n.Thresholds)-1]
}

type NpcFavorCatalog struct {
	MinimumLevel byte
	DailyLimit   byte
	Leaders      map[uint32]bool
	Colors       map[byte]bool
	archive      *pvf.Archive
	npcPaths     map[uint32]string
	common       map[uint32]NpcFavorGift
	extra        map[[2]uint32]NpcFavorGift
	npcs         map[uint32]*NpcFavorNPC
}

// ImportNpcFavorCatalog parses etc/npcfavorsystem.etc and lazily resolves NPC
// scripts from list/npc.lst (favor thresholds and [favor sharing]).
func ImportNpcFavorCatalog(a *pvf.Archive) (*NpcFavorCatalog, error) {
	if a == nil {
		return nil, fmt.Errorf("npc favor catalog requires a script source")
	}
	cells, err := a.Tokens(npcFavorPath)
	if err != nil {
		return nil, err
	}
	minLevel := firstIntAfterLabel(cells, "[favor condition level]", 0)
	daily := firstIntAfterLabel(cells, "[favor gift limit]", 0)
	giftCount := firstIntAfterLabel(cells, "[favor gift item count]", 0)
	if minLevel <= 0 || minLevel > 255 || daily <= 0 || daily > 255 || giftCount <= 0 {
		return nil, fmt.Errorf("npc favor: invalid bounds")
	}
	out := &NpcFavorCatalog{
		MinimumLevel: byte(minLevel),
		DailyLimit:   byte(daily),
		Leaders:      map[uint32]bool{},
		Colors:       map[byte]bool{},
		archive:      a,
		common:       map[uint32]NpcFavorGift{},
		extra:        map[[2]uint32]NpcFavorGift{},
		npcs:         map[uint32]*NpcFavorNPC{},
	}
	for _, v := range intsAfterLabel(cells, "[total favor leader npc]") {
		if v > 0 {
			out.Leaders[uint32(v)] = true
		}
	}
	if len(out.Leaders) == 0 || len(out.Leaders) > 255 {
		return nil, fmt.Errorf("npc favor: invalid leader list")
	}
	ups := intsAfterLabel(cells, "[favor level point up]")
	if len(ups)%3 != 0 {
		return nil, fmt.Errorf("npc favor: invalid gift table")
	}
	for i := 0; i < len(ups); i += 3 {
		gift := NpcFavorGift{Count: uint32(giftCount), Min: ups[i+1], Max: ups[i+2]}
		if !validNpcFavorGift(gift) {
			return nil, fmt.Errorf("npc favor: invalid common gift range")
		}
		out.common[uint32(ups[i])] = gift
	}
	extraBlock := labelBlock(cells, "[extra favor gift]")
	if len(extraBlock)%6 != 0 {
		return nil, fmt.Errorf("npc favor: invalid extra gift table")
	}
	for i := 0; i < len(extraBlock); i += 6 {
		row := extraBlock[i : i+6]
		for j := 0; j < 5; j++ {
			if row[j].Type != 0 {
				return nil, fmt.Errorf("npc favor: non-numeric extra gift cell")
			}
		}
		if row[3].Value < 0 || row[4].Value < 0 {
			continue
		}
		key := [2]uint32{uint32(row[0].Value), uint32(row[1].Value)}
		gift := NpcFavorGift{Count: uint32(row[2].Value), Min: row[3].Value, Max: row[4].Value}
		if !validNpcFavorGift(gift) {
			return nil, fmt.Errorf("npc favor: invalid extra gift range")
		}
		if prev, ok := out.extra[key]; ok && prev != gift {
			return nil, fmt.Errorf("npc favor: conflicting extra gift rows")
		}
		out.extra[key] = gift
	}
	// Color map rows are 5 cells: color id + 4 color channels (last is a string ref).
	colors := labelBlock(cells, npcFavorColor)
	if len(colors)%5 != 0 {
		return nil, fmt.Errorf("npc favor: invalid color map")
	}
	for i := 0; i < len(colors); i += 5 {
		if colors[i].Type != 0 || colors[i].Value < 0 || colors[i].Value > 255 {
			return nil, fmt.Errorf("npc favor: invalid color id")
		}
		out.Colors[byte(colors[i].Value)] = true
	}
	return out, nil
}

func validNpcFavorGift(g NpcFavorGift) bool {
	return g.Count > 0 && g.Min > 0 && g.Max >= g.Min && g.Max <= 65535
}

func (c *NpcFavorCatalog) npcScript(id uint32) ([]pvf.Token, bool) {
	if c == nil || c.archive == nil {
		return nil, false
	}
	if c.npcPaths == nil {
		cells, err := c.archive.Tokens(npcListPath)
		if err != nil {
			c.npcPaths = map[uint32]string{}
		} else {
			paths, err := IndexedPaths(cells)
			if err != nil {
				c.npcPaths = map[uint32]string{}
			} else {
				c.npcPaths = paths
			}
		}
	}
	path, ok := c.npcPaths[id]
	if !ok || path == "" {
		return nil, false
	}
	if sc, err := ReadScript(c.archive, path); err == nil {
		return sc.Cells, true
	}
	if sc, err := ReadScript(c.archive, strings.ToLower(path)); err == nil {
		return sc.Cells, true
	}
	return nil, false
}

// Find returns the favor thresholds for a registered leader NPC.
func (c *NpcFavorCatalog) Find(id uint32) (*NpcFavorNPC, bool) {
	if c == nil || !c.Leaders[id] {
		return nil, false
	}
	if npc, ok := c.npcs[id]; ok {
		return npc, true
	}
	cells, ok := c.npcScript(id)
	if !ok {
		return nil, false
	}
	vals := intsAfterLabel(cells, "[favor level point]")
	if len(vals) == 0 {
		return nil, false
	}
	prev := int32(0)
	for _, v := range vals {
		if v <= 0 || v <= prev {
			return nil, false
		}
		prev = v
	}
	thresholds := make([]int32, len(vals))
	copy(thresholds, vals)
	npc := &NpcFavorNPC{ID: id, Thresholds: thresholds}
	c.npcs[id] = npc
	return npc, true
}

// GiftRecipient accepts either a leader NPC or a shared NPC whose
// [favor sharing] points at a leader.
func (c *NpcFavorCatalog) GiftRecipient(id uint32) (*NpcFavorNPC, bool) {
	if c == nil {
		return nil, false
	}
	if c.Leaders[id] {
		return c.Find(id)
	}
	cells, ok := c.npcScript(id)
	if !ok {
		return nil, false
	}
	sharing := intsAfterLabel(cells, "[favor sharing]")
	if len(sharing) != 1 {
		return nil, false
	}
	leader := uint32(sharing[0])
	if !c.Leaders[leader] {
		return nil, false
	}
	return c.Find(leader)
}

// Quote returns the gift reward range for (npc, item). npc must be a leader id.
func (c *NpcFavorCatalog) Quote(npc uint32, item uint32) (NpcFavorGift, bool) {
	if c == nil || !c.Leaders[npc] {
		return NpcFavorGift{}, false
	}
	if g, ok := c.extra[[2]uint32{npc, item}]; ok {
		return g, true
	}
	if g, ok := c.extra[[2]uint32{0xffffffff, item}]; ok {
		return g, true
	}
	g, ok := c.common[item]
	return g, ok
}

// ---------------------------------------------------------------------------
// flat token helpers shared by the compat catalogs
// ---------------------------------------------------------------------------

// labelBlock returns the tokens following a top-level label up to the next
// Type==3 label (the script uses explicit [/label] terminators as well).
func labelBlock(cells []pvf.Token, label string) []pvf.Token {
	for i := 0; i < len(cells); i++ {
		if cells[i].Type == 3 && cells[i].Text == label {
			j := i + 1
			for j < len(cells) && cells[j].Type != 3 {
				j++
			}
			return cells[i+1 : j]
		}
	}
	return nil
}

func intsAfterLabel(cells []pvf.Token, label string) []int32 {
	block := labelBlock(cells, label)
	out := make([]int32, 0, len(block))
	for _, t := range block {
		if t.Type == 0 {
			out = append(out, t.Value)
		}
	}
	return out
}

func firstIntAfterLabel(cells []pvf.Token, label string, missing int32) int32 {
	vals := intsAfterLabel(cells, label)
	if len(vals) == 0 {
		return missing
	}
	return vals[0]
}
