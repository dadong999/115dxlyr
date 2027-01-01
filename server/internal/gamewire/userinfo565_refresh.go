package gamewire

import (
	"encoding/binary"
	"fmt"
)

// 56.5 actor_detail wire offsets. The outer envelope is five bytes and the
// native nested reader consumes the state, actor identity, progress, combat
// block, then the worn-equipment section. Run19's live reader trace fixes the
// actor/XP/combat boundaries; the zero-row equipment path consumes a one-byte
// count followed by the same 14-byte tail used by EquipmentDetailSection.
//
// ActorDetail565EquipmentOffset points at the u8 worn-row count in the wire
// body (outer five bytes + nested offset 354).
const (
	actorDetail565FameOffset           = 5 + 21
	actorDetail565XPOffset             = 5 + 254
	actorDetail565CombatLengthOffset   = 5 + 262
	ActorDetail565EquipmentOffset      = 5 + 354
	actorDetail565AfterEquipmentOffset = 5 + 369
	actorDetail565EquipmentEmptyLen    = 15 // count byte + 14-byte empty tail
	actorDetail565MaxEquipmentRowCount = 50
	actorDetail565SkillPageIndexOffset = 5 + 369 + 19
	actorDetail565TailCapacity         = actorDetail565ProbeNestedLen - 369
)

// SetActorDetailFame565 updates the current fame in the CN 252-byte town
// state, both on entry and after variable-length equipment refreshes.
func SetActorDetailFame565(body []byte, fame uint32) error {
	if !IsEntry565ActorDetail(body) {
		return fmt.Errorf("fame: invalid 56.5 actor detail")
	}
	binary.LittleEndian.PutUint32(body[actorDetail565FameOffset:], fame)
	return nil
}

// actorDetail565SkillTail builds the post-equipment tail consumed by the 56.5
// actor_detail reader. The native run19/run25 traces read exactly 149 bytes
// here for two empty pages; V5's TownSlayerStatsCn115 reference fills the same
// section with page index 255, two skill pages, and a 21-byte footer. Each
// learned skill row is the legacy ID(u16)+level(u8) triple followed by the
// fixed 53-byte page extension. The builder keeps the accepted 1024-byte
// nested envelope by zero-padding the unused tail, while publishing all
// current skills in both pages.
func actorDetail565SkillTail(trees [2][]Skill, creatureLevel byte) ([]byte, error) {
	tail := make([]byte, 0, actorDetail565TailCapacity)
	tail = append(tail, make([]byte, 19)...)
	tail = append(tail, 255) // active skill page index
	for _, skills := range trees {
		if len(skills) > 255 {
			return nil, fmt.Errorf("actor_detail565: too many skills in page")
		}
		tail = append(tail, byte(len(skills)))
		for _, skill := range skills {
			if skill.ID == 0 || skill.Level == 0 {
				return nil, fmt.Errorf("actor_detail565: invalid learned skill")
			}
			tail = binary.LittleEndian.AppendUint16(tail, skill.ID)
			tail = append(tail, skill.Level)
		}
		tail = append(tail, make([]byte, 53)...)
	}
	tail = append(tail, creatureLevel) // attributes pet only, never the appearance override
	tail = append(tail, make([]byte, 20)...)
	if len(tail) > actorDetail565TailCapacity {
		return nil, fmt.Errorf("actor_detail565: skill tail %d exceeds capacity %d", len(tail), actorDetail565TailCapacity)
	}
	return append(tail, make([]byte, actorDetail565TailCapacity-len(tail))...), nil
}

// RefreshActorDetail565 rebuilds the variable-length equipment section of a
// baseline 56.5 actor_detail snapshot and publishes the current experience
// and learned-skill pages.
//
// base must be the accepted fixed-size template produced by
// UserInfoAddition565 (empty equipment section). The captured 252-byte state
// and 87-byte combat block stay byte-for-byte unchanged. rows are the complete
// current worn set (normal gear and/or avatars), not a delta. The returned
// packet is a fresh slice; base is never mutated.
func RefreshActorDetail565(base []byte, actor uint16, xp uint64, rows []SpaceRow, trees ...[2][]Skill) ([]byte, error) {
	if !IsEntry565ActorDetail(base) {
		return nil, fmt.Errorf("refresh actor_detail565: invalid 56.5 base envelope")
	}
	if len(base) != actorDetail565Len || base[ActorDetail565EquipmentOffset] != 0 {
		return nil, fmt.Errorf("refresh actor_detail565: expected empty-equipment baseline (len=%d count=%d)", len(base), base[ActorDetail565EquipmentOffset])
	}
	if actor == 0 || actor == 65535 {
		return nil, fmt.Errorf("refresh actor_detail565: invalid actor %d", actor)
	}
	if got := binary.LittleEndian.Uint16(base[257:259]); got != actor {
		return nil, fmt.Errorf("refresh actor_detail565: base actor=%d, want %d", got, actor)
	}
	section, err := EquipmentDetailSection(rows)
	if err != nil {
		return nil, fmt.Errorf("refresh actor_detail565 equipment: %w", err)
	}
	var skillTrees [2][]Skill
	if len(trees) > 0 {
		skillTrees = trees[0]
	}
	var creatureLevel byte
	for _, row := range rows {
		if binary.LittleEndian.Uint16(row.Record[:2]) == 26 {
			creatureLevel = row.CreatureLevel
		}
	}
	tail, err := actorDetail565SkillTail(skillTrees, creatureLevel)
	if err != nil {
		return nil, err
	}
	// Rank changes can change both page offsets. Copy only the per-page
	// options from the last committed snapshot, never the old skill rows.
	before, err := skillOptionSlices(base[actorDetail565AfterEquipmentOffset:])
	if err != nil {
		return nil, err
	}
	after, err := skillOptionSlices(tail)
	if err != nil {
		return nil, err
	}
	for i := range after {
		copy(after[i], before[i])
	}
	out := make([]byte, 0, len(base)-actorDetail565EquipmentEmptyLen+len(section))
	out = append(out, base[:ActorDetail565EquipmentOffset]...)
	binary.LittleEndian.PutUint64(out[actorDetail565XPOffset:actorDetail565XPOffset+8], xp)
	out = append(out, section...)
	out = append(out, tail...)
	if !IsEntry565ActorDetail(out) {
		return nil, fmt.Errorf("refresh actor_detail565: result failed structural validation (len=%d)", len(out))
	}
	return out, nil
}

// SetActorDetailExplorerLevel565 mirrors C# ExplorerEffectCn115.Footer: the
// 19-byte stats footer at the start of the post-equipment tail carries the
// account's adventure-club level in its u32 at +8. The footer template must be
// the zero mode-1 layout; anything else is left untouched.
func SetActorDetailExplorerLevel565(body []byte, level uint32) ([]byte, error) {
	if !IsEntry565ActorDetail(body) || len(body) < actorDetail565AfterEquipmentOffset+actorDetail565TailCapacity {
		return nil, fmt.Errorf("explorer effect: invalid 56.5 actor detail")
	}
	off := len(body) - actorDetail565TailCapacity
	if body[off+3] != 0 || binary.LittleEndian.Uint32(body[off+4:]) != 0 {
		return nil, fmt.Errorf("unsupported mode1 explorer footer")
	}
	out := append([]byte(nil), body...)
	binary.LittleEndian.PutUint32(out[off+8:], level)
	return out, nil
}
