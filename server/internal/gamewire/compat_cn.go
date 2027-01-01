package gamewire

import (
	"encoding/binary"
	"errors"
	"math"
)

// This file holds the CN 115 wire codecs used by the compatibility handlers
// for systems that the Go server did not implement before. Layouts mirror the
// C# DNF115CN.Protocol.Game types named in each comment.

var errCompatShort = errors.New("short compat request")

// CompatCodecError reports an invalid request body for a compat handler.
type CompatCodecError struct{ Msg string }

func (e *CompatCodecError) Error() string { return e.Msg }

func codecErr(msg string) error { return &CompatCodecError{Msg: msg} }

// ---- generic failure bodies ----

// CompatFail16: 16-byte failure with a uint16 code at offset 1 ([0]=0).
func CompatFail16(code uint16) []byte {
	b := make([]byte, 16)
	binary.LittleEndian.PutUint16(b[1:], code)
	return b
}

// CompatFail8: 8-byte failure with a uint16 code at offset 1 ([0]=0).
func CompatFail8(code uint16) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint16(b[1:], code)
	return b
}

// CompatFail3: 3-byte failure ([0]=0, code little-endian at 1).
func CompatFail3(code uint16) []byte {
	b := make([]byte, 3)
	binary.LittleEndian.PutUint16(b[1:], code)
	return b
}

// ---- CubeContractCn115 (527 select / 889 snapshot) ----

func ParseCubeContract(body []byte) (opaque, selection byte, err error) {
	if len(body) != 16 {
		return 0, 0, codecErr("invalid cube selection length")
	}
	return body[0], body[1], nil
}

func CubeContractReply(opaque, selection byte) []byte {
	b := make([]byte, 16)
	b[0], b[1], b[2] = 1, opaque, selection
	return b
}

func CubeContractSnapshot(opaque, selection byte) []byte {
	return []byte{opaque, selection, 0, 0, 0, 0, 0, 0}
}

// ---- NpcFavorCn115 (806 operation / 733 snapshot) ----

type NpcFavorColor struct{ Slot, Value byte }

type NpcFavorRequest struct {
	Operation byte
	Npc       uint32
	Space     byte
	Slot      int16
	Colors    []NpcFavorColor
}

type NpcFavorEntry struct {
	Npc    uint32
	Point  uint32
	Opaque byte
	Colors []NpcFavorColor
}

func ParseNpcFavor(body []byte) (NpcFavorRequest, error) {
	var r NpcFavorRequest
	if len(body) != 8 && len(body) != 16 {
		return r, codecErr("invalid favor request length")
	}
	op := body[0]
	npc := binary.LittleEndian.Uint32(body[1:])
	if npc == 0 || npc > math.MaxInt32 {
		return r, codecErr("invalid favor NPC")
	}
	if op == 0 || op == 2 {
		if len(body) != 8 {
			return r, codecErr("invalid gift request length")
		}
		return NpcFavorRequest{Operation: op, Npc: npc, Space: body[5], Slot: int16(binary.LittleEndian.Uint16(body[6:]))}, nil
	}
	if op != 1 {
		return r, codecErr("invalid favor operation")
	}
	n := int(body[5])
	if n < 1 || n > 4 || 6+n*2 > len(body) {
		return r, codecErr("invalid favor dye request")
	}
	colors := make([]NpcFavorColor, n)
	seen := map[byte]bool{}
	for i := 0; i < n; i++ {
		c := NpcFavorColor{Slot: body[6+i*2], Value: body[7+i*2]}
		if c.Slot > 4 || (c.Slot == 4 && c.Value != 0) || seen[c.Slot] {
			return r, codecErr("invalid or duplicate NPC dye slot")
		}
		seen[c.Slot] = true
		colors[i] = c
	}
	return NpcFavorRequest{Operation: 1, Npc: npc, Colors: colors}, nil
}

func NpcFavorGiftResult(operation byte, npc uint32, delta uint16, total uint32, opaque byte) []byte {
	b := make([]byte, 16)
	b[0], b[1] = 1, operation
	binary.LittleEndian.PutUint32(b[2:], npc)
	binary.LittleEndian.PutUint16(b[6:], delta)
	binary.LittleEndian.PutUint32(b[8:], total)
	b[12] = opaque
	return b
}

func NpcFavorDyeResult(npc uint32, colors []NpcFavorColor) []byte {
	b := make([]byte, 16)
	b[0], b[1] = 1, 1
	binary.LittleEndian.PutUint32(b[2:], npc)
	b[6] = byte(len(colors))
	for i, c := range colors {
		if 8+i*2 < len(b) {
			b[7+i*2], b[8+i*2] = c.Slot, c.Value
		}
	}
	return b
}

func NpcFavorSnapshot(entries []NpcFavorEntry) []byte {
	b := []byte{byte(len(entries))}
	for _, e := range entries {
		var head [10]byte
		binary.LittleEndian.PutUint32(head[0:], e.Npc)
		binary.LittleEndian.PutUint32(head[4:], e.Point)
		head[8] = e.Opaque
		head[9] = byte(len(e.Colors))
		b = append(b, head[:]...)
		for _, c := range e.Colors {
			b = append(b, c.Slot, c.Value)
		}
	}
	for len(b)%8 != 0 {
		b = append(b, 0)
	}
	return b
}

// ---- RosterBackgroundCn115 (1725 select / 1759 restore) ----

type RosterBackground struct {
	Category byte
	ID       uint16
}

type RosterBackgroundOwned struct {
	Background RosterBackground
	ExpiresAt  uint32
}

func ParseRosterBackground(body []byte) (RosterBackground, uint16, error) {
	if len(body) != 16 || body[0] > 1 {
		return RosterBackground{}, 0, codecErr("invalid roster background request")
	}
	for _, v := range body[5:] {
		if v != 0 {
			return RosterBackground{}, 0, codecErr("invalid roster background padding")
		}
	}
	id := binary.LittleEndian.Uint16(body[1:])
	page := binary.LittleEndian.Uint16(body[3:])
	if id > 32767 || page >= 5 {
		return RosterBackground{}, 0, codecErr("invalid background page or identity")
	}
	return RosterBackground{Category: body[0], ID: id}, page, nil
}

func RosterBackgroundRestore(selected [5]RosterBackground, owned []RosterBackgroundOwned, opaque byte) []byte {
	b := make([]byte, 0, 40+len(owned)*7)
	for _, s := range selected {
		var row [7]byte
		row[0] = s.Category
		binary.LittleEndian.PutUint16(row[1:], s.ID)
		b = append(b, row[:]...)
	}
	b = append(b, opaque, byte(len(owned)))
	for _, o := range owned {
		var row [7]byte
		row[0] = o.Background.Category
		binary.LittleEndian.PutUint16(row[1:], o.Background.ID)
		binary.LittleEndian.PutUint32(row[3:], o.ExpiresAt)
		b = append(b, row[:]...)
	}
	return b
}

// ---- SkinSlotCn115 (857) ----

func ParseSkinSlot(body []byte) (int16, uint16, error) {
	if len(body) != 16 {
		return 0, 0, codecErr("invalid C857 frame")
	}
	for _, v := range body[4:] {
		if v != 0 {
			return 0, 0, codecErr("invalid C857 extent")
		}
	}
	source := int16(binary.LittleEndian.Uint16(body[0:]))
	slot := binary.LittleEndian.Uint16(body[2:])
	if source < -1 || (slot != 11 && slot != 33) {
		return 0, 0, codecErr("invalid C857 slot")
	}
	return source, slot, nil
}

func SkinSlotResult(slot, code uint16) []byte {
	b := make([]byte, 16)
	if code != 0 {
		b[0] = 0
		binary.LittleEndian.PutUint16(b[1:], code)
		binary.LittleEndian.PutUint16(b[3:], slot)
		return b
	}
	b[0] = 1
	binary.LittleEndian.PutUint16(b[1:], slot)
	return b
}

// ---- WeiyangCraftCn115 (1892 compass funding) ----

func ParseWeiyangFunding(body []byte) (int32, error) {
	if len(body) != 5 && len(body) != 16 {
		return 0, codecErr("invalid weiyang funding request")
	}
	return int32(binary.LittleEndian.Uint32(body[1:])), nil
}

func WeiyangFundingResultPadded(accepted bool, code uint16) []byte {
	b := make([]byte, 16)
	if accepted {
		b[0] = 1
		return b
	}
	binary.LittleEndian.PutUint16(b[1:], code)
	return b
}

// ---- WishItemsCn115 (1346 save / 1280 snapshot) ----

func ParseWishItems(body []byte) (byte, []uint32, error) {
	if len(body) < 2 || body[0] > 1 || body[1] > 5 || len(body) < 2+int(body[1])*4 {
		return 0, nil, codecErr("invalid CN wish list")
	}
	n := int(body[1])
	items := make([]uint32, n)
	seen := map[uint32]bool{}
	for i := 0; i < n; i++ {
		id := binary.LittleEndian.Uint32(body[2+i*4:])
		if id != 0 {
			if seen[id] {
				return 0, nil, codecErr("repeated nonempty wish slot")
			}
			seen[id] = true
		}
		items[i] = id
	}
	return body[0], items, nil
}

func WishItemsSnapshot(first, second []uint32) []byte {
	b := []byte{2}
	for kind, group := range [][]uint32{first, second} {
		b = append(b, byte(kind), byte(len(group)))
		for _, id := range group {
			b = binary.LittleEndian.AppendUint32(b, id)
		}
	}
	return b
}

func WishItemsSaved(ok bool) []byte {
	if ok {
		return []byte{1}
	}
	return []byte{0, 1, 0}
}

// ---- ItemTransformationCn115 (874 / 1962) ----

type ItemTransformRequest struct {
	TargetSpace byte
	TargetSlot  uint16
	TargetItem  uint32
	TicketSlot  uint16
	Selection   byte
}

type ChoiceTransformRequest struct {
	Pad         byte
	TargetSpace byte
	TargetSlot  uint16
	TicketSlot  uint16
	ChosenItem  uint32
}

func ParseItemTransformation(body []byte) (ItemTransformRequest, error) {
	var r ItemTransformRequest
	if len(body) != 10 && len(body) != 16 {
		return r, codecErr("invalid C874 request length")
	}
	r = ItemTransformRequest{
		TargetSpace: body[0],
		TargetSlot:  binary.LittleEndian.Uint16(body[1:]),
		TargetItem:  binary.LittleEndian.Uint32(body[3:]),
		TicketSlot:  binary.LittleEndian.Uint16(body[7:]),
		Selection:   body[9],
	}
	if r.TargetSlot > math.MaxInt16 || r.TicketSlot == 0 || r.TicketSlot > math.MaxInt16 || r.TargetItem == 0 || r.TargetItem > math.MaxInt32 || (r.TargetSpace == 0 && r.TargetSlot == r.TicketSlot) {
		return r, codecErr("invalid C874 parameters")
	}
	return r, nil
}

func ParseChoiceTransformation(body []byte) (ChoiceTransformRequest, error) {
	var r ChoiceTransformRequest
	if len(body) != 10 && len(body) != 16 {
		return r, codecErr("invalid C1962 request length")
	}
	r = ChoiceTransformRequest{
		Pad:         body[0],
		TargetSpace: body[1],
		TargetSlot:  binary.LittleEndian.Uint16(body[2:]),
		TicketSlot:  binary.LittleEndian.Uint16(body[4:]),
		ChosenItem:  binary.LittleEndian.Uint32(body[6:]),
	}
	if r.TargetSlot > math.MaxInt16 || r.TicketSlot == 0 || r.TicketSlot > math.MaxInt16 || r.ChosenItem == 0 || r.ChosenItem > math.MaxInt32 || (r.TargetSpace == 0 && r.TargetSlot == r.TicketSlot) {
		return r, codecErr("invalid C1962 parameters")
	}
	return r, nil
}

func ItemTransformFailure(code uint16) []byte { return CompatFail16(code) }

func ChoiceTransformFailure(code uint16) []byte {
	b := make([]byte, 16)
	binary.LittleEndian.PutUint16(b[1:], code)
	return b
}

func ChoiceTransformSuccess(space byte, slot uint16) []byte {
	b := make([]byte, 16)
	b[0] = 1
	b[5] = space
	binary.LittleEndian.PutUint16(b[6:], slot)
	return b
}

// ---- AvatarRecastCn115 (795) ----

type AvatarRecastSource struct {
	Slot uint16
	Item uint32
}

type AvatarRecastRequest struct {
	Mode    uint16
	Sources []AvatarRecastSource
	Option  uint16
}

func ParseAvatarRecast(body []byte) (AvatarRecastRequest, error) {
	var r AvatarRecastRequest
	if len(body) < 2 {
		return r, codecErr("short avatar recast request")
	}
	mode := binary.LittleEndian.Uint16(body)
	n := 0
	switch mode {
	case 0:
		n = 6
	case 1:
		n = 1
	default:
		return r, codecErr("invalid recast mode")
	}
	used := 4 + 6*n
	padded := (used + 7) / 8 * 8
	if len(body) != padded {
		return r, codecErr("invalid recast length/padding")
	}
	for _, v := range body[used:] {
		if v != 0 {
			return r, codecErr("invalid recast padding")
		}
	}
	seen := map[uint16]bool{}
	r.Mode = mode
	for i := 0; i < n; i++ {
		s := AvatarRecastSource{Slot: binary.LittleEndian.Uint16(body[2+i*6:]), Item: binary.LittleEndian.Uint32(body[4+i*6:])}
		if s.Slot > 32767 || s.Item == 0 || s.Item > math.MaxInt32 || seen[s.Slot] {
			return r, codecErr("invalid recast source")
		}
		seen[s.Slot] = true
		r.Sources = append(r.Sources, s)
	}
	r.Option = binary.LittleEndian.Uint16(body[2+n*6:])
	return r, nil
}

func AvatarRecastSuccess(req AvatarRecastRequest, slot uint16, item, instance uint32) []byte {
	num := 2 + len(req.Sources)*4
	b := make([]byte, (num+20+7)/8*8)
	b[0] = 1
	b[1] = byte(len(req.Sources))
	for i, s := range req.Sources {
		b[2+i*4] = 1
		binary.LittleEndian.PutUint16(b[3+i*4:], s.Slot)
		b[5+i*4] = 1
	}
	binary.LittleEndian.PutUint16(b[num:], slot)
	binary.LittleEndian.PutUint32(b[num+2:], item)
	binary.LittleEndian.PutUint32(b[num+6:], instance)
	binary.LittleEndian.PutUint16(b[num+10:], req.Option)
	return b
}

func AvatarRecastFailure(code uint16) []byte { return CompatFail8(code) }

// ---- AssaultCn115 (1539) ----

func ParseAssaultSelection(body []byte) (int32, bool) {
	if len(body) != 4 && len(body) != 8 {
		return 0, false
	}
	if len(body) == 8 {
		for _, v := range body[4:] {
			if v != 0 {
				return 0, false
			}
		}
	}
	v := int32(binary.LittleEndian.Uint32(body))
	if v <= 0 {
		return 0, false
	}
	return v, true
}

func AssaultSelection(dungeon, kind int32) []byte {
	b := make([]byte, 9)
	b[0] = 1
	binary.LittleEndian.PutUint32(b[1:], uint32(dungeon))
	binary.LittleEndian.PutUint32(b[5:], uint32(kind))
	return b
}

func AssaultFailure() []byte { return []byte{0, 236, 0} }

// ---- RubyCurseCn115 (1720 claim / 1876 compound / 1730 account snapshot) ----

func ParseRubyClaim(body []byte) ([]int32, error) {
	if len(body) != 20 && len(body) != 32 {
		return nil, codecErr("invalid Ruby claim extent")
	}
	var slots []int32
	seen := map[int32]bool{}
	for i := 0; i < 5; i++ {
		v := int32(binary.LittleEndian.Uint32(body[i*4:]))
		if v < -1 || v >= 100 || (v >= 0 && seen[v]) {
			return nil, codecErr("invalid Ruby claim slot")
		}
		if v >= 0 {
			seen[v] = true
			slots = append(slots, v)
		}
	}
	return slots, nil
}

func ParseRubyCompound(body []byte) ([]int32, error) {
	if len(body) != 25 && len(body) != 32 {
		return nil, codecErr("invalid Ruby compound extent")
	}
	n := int(int32(binary.LittleEndian.Uint32(body[1:])))
	if n < 0 || n > 5 {
		return nil, codecErr("invalid Ruby compound count")
	}
	slots := make([]int32, n)
	seen := map[int32]bool{}
	for i := 0; i < n; i++ {
		v := int32(binary.LittleEndian.Uint32(body[5+i*4:]))
		if v < 0 || v >= 100 || seen[v] {
			return nil, codecErr("invalid Ruby compound slot")
		}
		seen[v] = true
		slots[i] = v
	}
	return slots, nil
}

func RubyCurseAccount(boxes, claimed []int32, refresh byte, reserved int32) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(boxes)))
	for _, v := range boxes {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	b = binary.LittleEndian.AppendUint32(b, uint32(len(claimed)))
	for _, v := range claimed {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	b = append(b, refresh, byte(len(claimed)))
	b = binary.LittleEndian.AppendUint32(b, uint32(reserved))
	return b
}

// ---- SkyExplorationCn115 (2425 start / 2426 accelerate / 2427 reward / 2870 info) ----

func ParseSkyStart(body []byte) (byte, byte, error) {
	if len(body) < 2 {
		return 0, 0, codecErr("invalid sky start length")
	}
	return body[0], body[1], nil
}

func ParseSkyAccelerate(body []byte) (byte, uint32, error) {
	if len(body) < 5 {
		return 0, 0, codecErr("invalid sky accelerate length")
	}
	return body[0], binary.LittleEndian.Uint32(body[1:]), nil
}

func SkyInfoBody(state, activeRoute byte, startUnix, accel uint32, weekly [5]byte) []byte {
	b := make([]byte, 19)
	b[0], b[1] = state, activeRoute
	binary.LittleEndian.PutUint32(b[2:], startUnix)
	binary.LittleEndian.PutUint32(b[6:], accel)
	copy(b[14:], weekly[:])
	return b
}

func SkyStartSuccess(route byte, startUnix uint32) []byte {
	b := make([]byte, 13)
	b[0], b[3] = 1, route
	binary.LittleEndian.PutUint32(b[4:], startUnix)
	return b
}

func SkyAccelerateSuccess(used uint32, reduced int32, remaining uint32) []byte {
	b := make([]byte, 15)
	b[0] = 1
	binary.LittleEndian.PutUint32(b[3:], used)
	binary.LittleEndian.PutUint32(b[7:], uint32(reduced))
	binary.LittleEndian.PutUint32(b[11:], remaining)
	return b
}

func SkyRewardSuccess(items [][2]uint32) []byte {
	b := make([]byte, 47)
	b[0] = 1
	n := len(items)
	if n > 5 {
		n = 5
	}
	binary.LittleEndian.PutUint32(b[3:], uint32(n))
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint32(b[7+i*4:], items[i][0])
		binary.LittleEndian.PutUint32(b[27+i*4:], items[i][1])
	}
	return b
}

func SkyFailure(code uint16) []byte { return CompatFail8(code) }

// ---- TotalWarCn115 (2065 start / 2282 state / 2283 gauge / 2284 reward) ----

func TotalWarStartFailure(code uint16, reason int32, members [4]int32) []byte {
	b := make([]byte, 23)
	binary.LittleEndian.PutUint16(b[1:], code)
	binary.LittleEndian.PutUint32(b[3:], uint32(reason))
	for i := 0; i < 4; i++ {
		binary.LittleEndian.PutUint32(b[7+i*4:], uint32(members[i]))
	}
	return b
}

// ---- PassEventCn115 (2486 claim, 2996-2998 notifications) ----

type PassClaimRequest struct {
	EventID uint32
	Paid    bool
	Kind    byte
	Value   uint32
}

func ParsePassClaim(body []byte) (PassClaimRequest, error) {
	if len(body) < 11 || len(body) > 64 {
		return PassClaimRequest{}, codecErr("unsupported C2486 body length")
	}
	return PassClaimRequest{
		EventID: binary.LittleEndian.Uint32(body[1:]),
		Paid:    body[5] != 0,
		Kind:    body[6],
		Value:   binary.LittleEndian.Uint32(body[7:]),
	}, nil
}

func PassClaimReply(granted bool) []byte {
	b := make([]byte, 8)
	if granted {
		b[0] = 1
	}
	return b
}

// ---- SkillPreferencesCn115 (778, 1905, 2257, 2258, 2347) ----

func ParseSkillCommands(body []byte) (map[uint16][]byte, error) {
	if len(body) == 0 {
		return nil, codecErr("missing command snapshot")
	}
	out := map[uint16][]byte{}
	pos := 1
	for i := 0; i < int(body[0]); i++ {
		if pos+3 > len(body) {
			return nil, codecErr("truncated skill command")
		}
		skill := binary.LittleEndian.Uint16(body[pos:])
		n := int(body[pos+2])
		pos += 3
		if skill == 0 || pos+n > len(body) {
			return nil, codecErr("invalid skill command")
		}
		if _, dup := out[skill]; dup {
			return nil, codecErr("duplicate command skill")
		}
		out[skill] = append([]byte(nil), body[pos:pos+n]...)
		pos += n
	}
	for _, v := range body[pos:] {
		if v != 0 {
			return nil, codecErr("unexpected command payload")
		}
	}
	return out, nil
}

func SkillPreset(body []byte) ([]byte, error) {
	if len(body) != 16 {
		return nil, codecErr("expected 16-byte skill preset payload")
	}
	return append([]byte(nil), body[1:15]...), nil
}

func SkillPresets(first, second []byte) []byte {
	if len(first) != 14 || len(second) != 14 {
		return nil
	}
	out := make([]byte, 28)
	copy(out, first)
	copy(out[14:], second)
	return out
}

// ---- Option systems (1739/1740/2013/2014/2136/2137/2173) ----

func OptionGrowthFailure(code uint16) []byte { return CompatFail3(code) }

func OptionTransferSuccess(level bool, completion byte) []byte {
	if level {
		return []byte{1, completion}
	}
	return []byte{1}
}

func OptionCollectionSnapshot(entries [][3]uint32) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(entries)))
	for _, e := range entries {
		b = binary.LittleEndian.AppendUint32(b, e[0])
		b = binary.LittleEndian.AppendUint16(b, uint16(e[1]))
		b = binary.LittleEndian.AppendUint32(b, e[2])
	}
	return b
}

func OptionCollectionExchangeSuccess(item, rewards uint32, entries int32) []byte {
	b := make([]byte, 13)
	b[0] = 1
	binary.LittleEndian.PutUint32(b[1:], item)
	binary.LittleEndian.PutUint32(b[5:], rewards)
	binary.LittleEndian.PutUint32(b[9:], uint32(entries))
	return b
}

// ---- OculusCn115 (1737 start / 1763 state) ----

func OculusStateInfo(state, reason uint32, prayer, coins, used byte, ms uint32) []byte {
	b := make([]byte, 15)
	binary.LittleEndian.PutUint32(b[0:], state)
	binary.LittleEndian.PutUint32(b[4:], reason)
	b[8], b[9], b[10] = prayer, coins, used
	binary.LittleEndian.PutUint32(b[11:], ms)
	return b
}

// ---- EliteCompanionWireCn115 (1719 select / 1811 tag / 1382 / 1879) ----

func EliteTagAccepted() []byte { return []byte{1, 0, 0, 0, 0, 0, 0, 0} }

func EliteTagDone(mode uint16) []byte {
	b := make([]byte, 16)
	binary.LittleEndian.PutUint16(b, mode)
	return b
}

func EliteSelection522(mode uint16, slots [3]int32) []byte {
	b := make([]byte, 522)
	b[0] = 1
	binary.LittleEndian.PutUint16(b[2:], mode)
	binary.LittleEndian.PutUint32(b[24:], 0xffffffff)
	for i := 0; i < 3; i++ {
		binary.LittleEndian.PutUint32(b[28+i*4:], uint32(slots[i]))
	}
	return b
}

// ---- LegionCommandCn115.Failure and dungeon start failures ----

func LegionFailure(code uint16) []byte { return CompatFail3(code) }

func DungeonStartFailure23(code uint16, first int32, actors [4]int32) []byte {
	b := make([]byte, 23)
	binary.LittleEndian.PutUint16(b[1:], code)
	binary.LittleEndian.PutUint32(b[3:], uint32(first))
	for i := 0; i < 4; i++ {
		binary.LittleEndian.PutUint32(b[7+i*4:], uint32(actors[i]))
	}
	return b
}

func MeisterStartFailure(code uint16, actors [4]int32) []byte {
	b := make([]byte, 19)
	binary.LittleEndian.PutUint16(b[1:], code)
	for i := 0; i < 4; i++ {
		binary.LittleEndian.PutUint32(b[3+i*4:], uint32(actors[i]))
	}
	return b
}

// ---- Conquest115Cn115 (征讨115: 2282/2283 Dream Tower, 2350-2353 World Boss, 2471/2472 Ember) ----

// ConquestStartReply mirrors AzureMainCn115.StartReply: 1 byte on success,
// 19-byte failure [0, code u16, 4 x u32 actor slots = 0xffffffff].
func ConquestStartReply(accepted bool, code uint16) []byte {
	if accepted {
		return []byte{1}
	}
	b := make([]byte, 19)
	binary.LittleEndian.PutUint16(b[1:], code)
	for i := 0; i < 4; i++ {
		binary.LittleEndian.PutUint32(b[3+i*4:], 0xffffffff)
	}
	return b
}

// WorldBossModeBody N2762: 4-byte u32 mode.
func WorldBossModeBody(mode uint32) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, mode)
	return b
}

// WorldBossGaugeBody N2763: 24 bytes = 2 x [u32 rotation, i64 damage].
func WorldBossGaugeBody(normalRotation uint32, normalDamage int64, activeRotation uint32, challengeDamage int64) []byte {
	b := make([]byte, 24)
	binary.LittleEndian.PutUint32(b[0x00:], normalRotation)
	binary.LittleEndian.PutUint64(b[0x04:], uint64(max(0, normalDamage)))
	binary.LittleEndian.PutUint32(b[0x0c:], activeRotation)
	binary.LittleEndian.PutUint64(b[0x10:], uint64(max(0, challengeDamage)))
	return b
}

// WorldBossRecordBody N2768: 38 bytes.
func WorldBossRecordBody(modeFlag int32, best, total, contribution uint64, rank, players uint32, hasRecord, hasRankReward bool) []byte {
	b := make([]byte, 38)
	binary.LittleEndian.PutUint32(b[0x00:], uint32(modeFlag))
	binary.LittleEndian.PutUint64(b[0x04:], best)
	binary.LittleEndian.PutUint64(b[0x0c:], total)
	binary.LittleEndian.PutUint64(b[0x14:], contribution)
	binary.LittleEndian.PutUint32(b[0x1c:], rank)
	binary.LittleEndian.PutUint32(b[0x20:], players)
	if hasRecord {
		b[0x24] = 1
	}
	if hasRankReward {
		b[0x25] = 1
	}
	return b
}

// DreamTowerFloor is one N2626 floor row.
type DreamTowerFloor struct {
	Cleared bool
	Progress uint32
	Score    int64
}

// DreamTowerTownInfoBody N2626: 279 bytes.
func DreamTowerTownInfoBody(seasonScore uint64, currentFloor uint32, floors []DreamTowerFloor) []byte {
	b := make([]byte, 279)
	binary.LittleEndian.PutUint64(b[0x00:], seasonScore)
	if currentFloor == 0 {
		currentFloor = 1
	}
	binary.LittleEndian.PutUint32(b[0x08:], currentFloor)
	for i := 0; i < 15; i++ {
		off := 0x0c + i*13
		if i < len(floors) {
			f := floors[i]
			if f.Cleared {
				b[off] = 1
			}
			if f.Progress > 10000 {
				f.Progress = 10000
			}
			binary.LittleEndian.PutUint32(b[off+1:], f.Progress)
			if f.Score < 0 {
				f.Score = 0
			}
			binary.LittleEndian.PutUint64(b[off+5:], uint64(f.Score))
		}
	}
	for i := 0; i < 8; i++ {
		off := 0xcf + i*9
		b[off] = 0
		binary.LittleEndian.PutUint32(b[off+1:], 0xffffffff)
	}
	return b
}

// DreamTowerMilestonesBody N2629: 40 bytes = 10 x u32, 0xffffffff locked.
func DreamTowerMilestonesBody(unlocked int) []byte {
	b := make([]byte, 40)
	if unlocked < 0 {
		unlocked = 0
	}
	if unlocked > 10 {
		unlocked = 10
	}
	for i := 0; i < 10; i++ {
		v := uint32(0xffffffff)
		if i < unlocked {
			v = uint32(i)
		}
		binary.LittleEndian.PutUint32(b[i*4:], v)
	}
	return b
}
