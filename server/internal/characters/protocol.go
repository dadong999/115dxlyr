package characters

import (
	"encoding/binary"
	"fmt"
)

// The exact 55.9.19.0 client roster owner at 140321c06 subtracts 0x20
// from the wire slot total before handling expansion slots. This is a
// client-protocol capability. Keep the original header for small accounts.
const CurrentClientCharacterSlots = 32

// The V5 preset needs space for 69 jobs plus existing local characters.
// Only the total grows. The CN client still has 32 base slots.
const ExpandedCharacterSlots = 76

// The current row reader at 145a930ad tests bit0 and bit1 independently.
// The A21 flow identifies the same presentation bits as awakening costume and
// class-change selection effect. Both are client presentation capabilities;
// account premium contracts use a separate packet owner.
const currentClientSelectDisplayStateBits = 0x03

func NameRequest(p []byte) (string, int, error) {
	if len(p) < 4 {
		return "", 0, fmt.Errorf("short name length")
	}
	n := int(binary.LittleEndian.Uint32(p))
	if n < 1 || n > 31 || n > len(p)-4 {
		return "", 0, fmt.Errorf("invalid name length")
	}
	name, err := decodeName(p[4 : 4+n])
	if err != nil || !ValidName(name) {
		return "", 0, fmt.Errorf("invalid name")
	}
	return name, 4 + n, nil
}
func CreateRequest(p []byte) (byte, string, []byte, error) {
	if len(p) < 6 {
		return 0, "", nil, fmt.Errorf("short create request")
	}
	name, n, e := NameRequest(p[1:])
	if e != nil {
		return 0, "", nil, e
	}
	n++
	left := p[n:]
	if len(left) < 10 {
		return 0, "", nil, fmt.Errorf("short create options")
	}
	// The client writes ten option bytes (profession follows the name, then
	// ten option bytes; see CharacterMode). Anything after them is cipher
	// padding and is required to be zero.
	count := 12
	if len(left) < 12 {
		count = 10
	}
	for _, b := range left[count:] {
		if b != 0 {
			return 0, "", nil, fmt.Errorf("unknown creation tail")
		}
	}
	return p[0], name, append([]byte(nil), left[:count]...), nil
}

// CreationGrowth is the persisted branch selector written by the current
// create dialog. Its meaning is validated against the profession's PVF growth
// blocks before the character is committed.
func CreationGrowth(options []byte) byte {
	if len(options) >= 7 && options[4] == 255 && options[5] == 0 {
		return options[6]
	}
	return 0
}

// Character mode values of the current 55.9.19.0 client.
//
// The create dialog AradOdysseySelectModeWindow writes 2 into its mode global
// when the odyssey row is the selected one (1406a2916 loads the dialog
// selection, 1406a2923..1406a292e store 2 for it and 0 otherwise), and the
// character-create sender 141a34ada..141a34aec reads that same global and
// appends the result to the request's option block. On the wire the client
// writes ten option bytes; the two bytes our parser can also see after them
// are only Blowfish padding, which is why a short name sometimes yields a
// ten-byte block. The dialog value therefore lives at option index 8.
//
// The client never compares that dialog number again on the receive path. What
// it does test is the per-character byte the server returns inside the actor
// information block, read at 145a94bd5 into info+0x664 and compared with 5
// (14044e650 and siblings). This build's odyssey value is therefore 5, while a
// character created without the odyssey row keeps 0.
const (
	CharacterModeOrdinary = 0
	CharacterModeOdyssey  = 5
	// odysseyDialogMode is only ever a create-dialog request value.
	odysseyDialogMode = 2
	// creationModeIndex is the option byte the create dialog fills in.
	creationModeIndex = 8
)

// CharacterMode maps the create dialog's recorded option block onto the
// per-character mode the client expects. An unmodelled dialog answer keeps the
// ordinary mode instead of guessing at a new character type.
func CharacterMode(options []byte) byte {
	if len(options) > creationModeIndex && options[creationModeIndex] == odysseyDialogMode {
		return CharacterModeOdyssey
	}
	return CharacterModeOrdinary
}

func CreateSuccess(slot uint16, name string) []byte {
	raw, e := EncodeName(name)
	if e != nil {
		return Refusal()
	}
	b := binary.LittleEndian.AppendUint16([]byte{1}, slot)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(raw)))
	return append(b, raw...)
}
func Refusal() []byte { return []byte{0, 2, 0} }

// Current CN 145a8b820, mode 2: two mode flags, three slot words, one
// dword, row count, then the character callbacks and 10-byte list tail.
func EmptyList() []byte {
	b := make([]byte, 25)
	b[0] = 2
	binary.LittleEndian.PutUint16(b[3:], CurrentClientCharacterSlots)
	binary.LittleEndian.PutUint16(b[5:], CurrentClientCharacterSlots)
	b[15] = 1
	return b
}

// List implements the zero-equipment branch of CN row reader 145a92d10.
// The supplied client has a five-byte profession/level prefix, an 8-byte
// auxiliary block (145a8ee20), six account-status bytes, and a final extra
// byte. These differ from the DFO reference row. Optional records are empty.
func List(roles []Role) ([]byte, error) {
	return ListWithChannelUnlocks(roles, nil)
}

// ChannelUnlocks contains the channel types whose quest prerequisites this
// character completed. The channel server still checks admission on arrival.
type ChannelUnlocks map[uint32]bool

// ListWithChannelUnlocks applies the CN115 roster flags by role ID, not by the
// row number or display slot. Actor state has a different wire layout.
func ListWithChannelUnlocks(roles []Role, unlocks map[int64]ChannelUnlocks) ([]byte, error) {
	return listWithChannelUnlocks(roles, unlocks, false)
}

// ListWithChannelUnlocks567 is the 56.7.15 mode-2 roster. The client reads
// four extra bytes at the end of EACH role, before advancing to the next slot.
func ListWithChannelUnlocks567(roles []Role, unlocks map[int64]ChannelUnlocks) ([]byte, error) {
	return listWithChannelUnlocks(roles, unlocks, true)
}

func listWithChannelUnlocks(roles []Role, unlocks map[int64]ChannelUnlocks, cn567 bool) ([]byte, error) {
	if len(roles) > ExpandedCharacterSlots {
		return nil, fmt.Errorf("character capacity exceeded")
	}
	b := EmptyList()[:15]
	binary.LittleEndian.PutUint16(b[13:], uint16(len(roles)))
	zero := func(n int) { b = append(b, make([]byte, n)...) }
	for _, r := range roles {
		if r.Slot >= ExpandedCharacterSlots {
			return nil, fmt.Errorf("character slot outside expanded roster")
		}
		if r.Slot >= CurrentClientCharacterSlots {
			binary.LittleEndian.PutUint16(b[3:], ExpandedCharacterSlots)
		}
		rowStart := len(b)
		if !ValidName(r.Name) || r.Level == 0 || r.Profession > 17 || r.Growth > 15 || r.Awakening > 3 {
			return nil, fmt.Errorf("invalid stored role")
		}
		b = binary.LittleEndian.AppendUint16(b, r.Slot)
		raw, err := EncodeName(r.Name)
		if err != nil {
			return nil, err
		}
		b = binary.LittleEndian.AppendUint32(b, uint32(len(raw)))
		b = append(b, raw...)
		// Nested reader 145a91970 consumes two metadata bytes before the
		// profession/growth/level fields (calls at 145a9199d and 145a919dc).
		b = append(b, 0, 0)
		// 145a92e5d reads profession; e75 reads packed growth/awakening;
		// eb0 reads level. No leading reserved byte precedes profession.
		b = append(b, r.Profession, r.PackedGrowth(), r.Level, 0, 0)
		appearance, err := rosterEquipmentRows(r.Worn)
		if err != nil {
			return nil, err
		}
		b = append(b, byte(len(appearance)/35))
		b = append(b, appearance...)
		zero(4)
		zero(4)
		b = append(b, 0) // scalar, four flags, cosmetic count
		suffix := len(b)
		zero(8) // auxiliary record 145a8ee20
		zero(4 + 4 + 1 + 4 + 3)
		b = append(b, currentClientSelectDisplayStateBits)
		zero(6 + 28 + 4 + 2 + 3 + 16)
		// 145a9326d -> charinfo+648 -> 1402e4d56 places the model in
		// the one-based standing slot. The field is after the variable-length
		// appearance rows; omitting that term overwrites the high byte of the
		// last avatar template (observed for the weapon avatar on the select
		// page). Zero keeps the role in the normal list.
		b[rowStart+88+len(raw)+len(appearance)] = r.StandSlot
		// CN rosterEntryTailSuffix is 93 bytes. The first u32 after the
		// three standing / mode bytes carries the role's current fame.
		binary.LittleEndian.PutUint32(b[suffix+68:suffix+72], r.Fame)
		if r.BlackDiamond {
			b[suffix+23] = 1 // BlackDiamondCn115.WriteRosterFlag
		}
		remaining := uint16(0)
		if r.Fatigue > r.FatigueUsed {
			remaining = r.Fatigue - r.FatigueUsed
		}
		b = binary.LittleEndian.AppendUint16(b, remaining)
		b = binary.LittleEndian.AppendUint16(b, r.BonusFatigue)
		zero(4 + 1)
		// Cn115RosterUnlocks.ProjectFlags uses base 31 in the 93-byte
		// roster suffix. Alternative modes share one flag per activity.
		if unlocked := unlocks[r.ID]; len(unlocked) > 0 {
			tail := b[suffix:]
			if len(tail) != 93 {
				return nil, fmt.Errorf("unexpected CN roster tail size %d", len(tail))
			}
			for _, group := range [...]struct {
				offset        int
				first, second uint32
			}{
				{34, 45, 0}, {35, 50, 0}, {37, 67, 68}, {40, 76, 78},
				{42, 81, 0}, {43, 82, 83}, {44, 84, 0}, {47, 91, 0},
			} {
				if unlocked[group.first] || group.second != 0 && unlocked[group.second] {
					tail[group.offset] = 1
				}
			}
		}
		if cn567 {
			if r.Mode == CharacterModeOdyssey {
				b[suffix+67] = CharacterModeOdyssey
			}
			zero(4) // semantics unknown, leave the new per-role field unset
		}
	}
	b = append(b, 1, 0)
	zero(8)
	return b, nil
}

func rosterEquipmentRows(items []Item) ([]byte, error) {
	var rows []byte
	seen := map[uint16]bool{}
	for _, item := range items {
		// Pets have a separate town appearance record. Only their three
		// artifacts use the ordinary preview rows on the selection screen.
		if item.Space != 3 || item.Slot == 26 || item.Slot == 33 {
			continue
		}
		if item.Slot > 255 || item.Template == 0 || seen[item.Slot] {
			return nil, fmt.Errorf("invalid roster equipment")
		}
		seen[item.Slot] = true
		row := make([]byte, 35)
		row[0] = byte(item.Slot)
		binary.LittleEndian.PutUint32(row[1:5], item.Template)
		binary.LittleEndian.PutUint32(row[22:26], item.AvatarLook.Template)
		rows = append(rows, row...)
	}
	if len(seen) > 255 {
		return nil, fmt.Errorf("too many roster equipment rows")
	}
	return rows, nil
}
