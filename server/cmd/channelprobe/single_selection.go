package main

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/pvf"
)

// Dispatch one box with one or more explicit choices. Full outfits carry
// an avatar option array and continue to use openAvatarBox.
func isSingleSelection(p []byte, def catalog.Item, known bool) bool {
	if !known || !def.Stackable || def.Kind != "[booster selection]" || len(p) < 16 {
		return false
	}
	if len(p) == 16 || heldFixedAvatarSelection(def.ID) && len(p) == 24 {
		return true
	}
	plan, err := parseSingleSelection(def.Source)
	if err != nil {
		return false
	}
	for _, g := range plan.groups {
		if p[6] == g.Category && p[7] == g.Subcategory {
			return g.Group != "[avatar]"
		}
	}
	return false
}

type singleSelection struct {
	mode            int32
	groups          []catalog.BoxChoice
	rewardKind      string // extra type restriction for indirect class selectors
	boundSoul       bool
	roleBoundWeapon bool
}

func selectionExcludesRaid(s catalog.Script) bool {
	for _, place := range catalog.SectionTokens(s, "[action usable place]") {
		if place.Type == 6 && place.Text == "[dont use assult]" {
			return true
		}
	}
	return false
}

func selectionCategory(cells []pvf.Token) (catalog.BoxChoice, int, error) {
	return selectionRowsAt(cells, 3)
}

func selectionRowsAt(cells []pvf.Token, tag int) (catalog.BoxChoice, int, error) {
	var group catalog.BoxChoice
	if tag < 3 || tag >= len(cells) || cells[1].Type != 0 || cells[2].Type != 0 || cells[1].Value < 0 || cells[1].Value > 255 || cells[2].Value < 0 || cells[2].Value > 255 || cells[tag].Type != 3 {
		return group, 0, fmt.Errorf("invalid selection category header")
	}
	group.Category, group.Subcategory = byte(cells[1].Value), byte(cells[2].Value)
	group.Group = cells[tag].Text
	var width int
	switch group.Group {
	case "[avatar]":
		width = 4
	case "[equipment]", "[stackable]", "[etc]":
		width = 2
	default:
		return group, 0, fmt.Errorf("unsupported selection group %s", group.Group)
	}
	j := tag + 1
	ids := make(map[int32]bool)
	for j < len(cells) && cells[j].Type != 3 {
		if j+width > len(cells) {
			return group, 0, fmt.Errorf("truncated selection row")
		}
		row := make([]int32, width)
		for k, t := range cells[j : j+width] {
			if t.Type != 0 {
				return group, 0, fmt.Errorf("unverified selection row")
			}
			row[k] = t.Value
		}
		if row[0] <= 2 || row[1] <= 0 || ids[row[0]] {
			return group, 0, fmt.Errorf("invalid or duplicate selection reward")
		}
		ids[row[0]] = true
		group.Rows = append(group.Rows, row)
		j += width
	}
	// A second subgroup can impose extra grants or choices. Closing the
	// group and the category consecutively is mandatory.
	if len(group.Rows) == 0 || j+1 >= len(cells) || cells[j].Text != "[/"+group.Group[1:] || cells[j+1].Type != 3 || cells[j+1].Text != "[/booster select category]" {
		return group, 0, fmt.Errorf("incomplete or compound selection category")
	}
	return group, j + 2, nil
}

// Validate all action tags before selecting a row. Cosmetic and shop
// metadata have no effect on consumption. Material costs, event schedules,
// job filters, instance upgrades and unknown tags are not silently dropped.
func parseSingleSelection(s catalog.Script) (singleSelection, error) {
	return parseSelectionFor(s, 0)
}

func parseSelectionFor(s catalog.Script, note uint32) (singleSelection, error) {
	return parseSelectionScript(s, note, nil)
}

func parseSelectionScript(s catalog.Script, note uint32, class *classSelector) (singleSelection, error) {
	out := singleSelection{mode: -1}
	seen := map[string]bool{}
	keys := map[[2]byte]bool{}
	for i := 0; i < len(s.Cells); {
		field := s.Cells[i]
		if field.Type != 3 {
			return out, fmt.Errorf("unexpected selection data")
		}
		if field.Text == "[booster select category]" {
			read := selectionCategory
			if class != nil {
				read = class.category
			}
			choice, n, err := read(s.Cells[i:])
			if err != nil {
				return out, err
			}
			key := [2]byte{choice.Category, choice.Subcategory}
			if keys[key] {
				return out, fmt.Errorf("duplicate selection category")
			}
			keys[key] = true
			if len(choice.Rows) > 0 {
				out.groups = append(out.groups, choice)
			}
			i += n
			continue
		}
		end := i + 1
		for end < len(s.Cells) && s.Cells[end].Type != 3 {
			end++
		}
		v := s.Cells[i+1 : end]
		i = end
		switch field.Text {
		case "[stackable type]", "[booster selection num]", "[usable job]", "[minimum level]", "[action usable place]":
			if seen[field.Text] {
				return out, fmt.Errorf("duplicate selection condition %s", field.Text)
			}
			seen[field.Text] = true
		}
		if note != 0 {
			handled, err := miracleSelectionField(note, field.Text, v, seen)
			if err != nil {
				return out, err
			}
			if handled {
				continue
			}
		}
		if class != nil {
			handled, err := class.field(field.Text, v, seen)
			if err != nil {
				return out, err
			}
			if handled {
				continue
			}
		}
		switch field.Text {
		case "[stackable type]":
			if len(v) != 2 || v[0].Type != 6 || v[0].Text != "[booster selection]" || v[1].Type != 0 || v[1].Value != 0 {
				return out, fmt.Errorf("not a plain selection box")
			}
		case "[booster selection num]":
			if len(v) != 1 || v[0].Type != 0 || v[0].Value < 0 || v[0].Value > 255 {
				return out, fmt.Errorf("invalid selection count")
			}
			out.mode = v[0].Value
		case "[usable job]":
			if len(v) != 1 || v[0].Type != 6 || v[0].Text != "[all]" {
				return out, fmt.Errorf("selection has a job restriction")
			}
		case "[minimum level]":
			if len(v) != 1 || v[0].Type != 0 || v[0].Value < 1 || v[0].Value > 115 {
				return out, fmt.Errorf("invalid selection minimum level")
			}
		case "[action usable place]":
			// The dispatcher guarantees town, but does not distinguish
			// Seria's room from other town areas. Raid exclusion is
			// enforced at dispatch, before consuming the selection.
			if len(v) == 3 && v[2].Type == 6 && v[2].Text == "[dont use assult]" {
				v = v[:2]
			}
			if len(v) != 2 || v[0].Type != 6 || v[1].Type != 6 ||
				!(v[0].Text == "[seria room]" && v[1].Text == "[village]" || v[1].Text == "[seria room]" && v[0].Text == "[village]") {
				return out, fmt.Errorf("selection has a place restriction")
			}
		case "[name]", "[name2]", "[explain]", "[detail explain for stackable]", "[flavor text]",
			"[grade]", "[rarity]", "[weight]", "[price]", "[value]", "[zero price]", "[attach type]",
			"[icon]", "[icon marks]", "[/icon marks]", "[move wav]", "[field image]", "[stack limit]",
			"[item category]", "[/item category]", "[/usable job]", "[/action usable place]",
			"[booster category num]", "[booster category name]", "[/booster category name]",
			"[default select]", "[default select auto job and growType]", "[default select auto growType]",
			"[hide booster info]", "[disable open at once]", "[item info to show together]",
			"[purchase limit]", "[/purchase limit]", "[trade limit]", "[bidding start price]",
			"[mileage item version]", "[recommend]", "[additional effect ani]", "[npc gift disallowance]",
			"[open confirm ui path]", "[open confirm input message]", "[open confirm window on use]":
		default:
			return out, fmt.Errorf("unsupported selection condition %s", field.Text)
		}
	}
	if !seen["[stackable type]"] || !seen["[usable job]"] || !seen["[minimum level]"] || out.mode < 0 || len(out.groups) == 0 {
		return out, fmt.Errorf("incomplete selection metadata")
	}
	if note != 0 {
		if err := validateMiracleGroups(note, out, seen); err != nil {
			return out, err
		}
	}
	if class != nil {
		if err := class.validate(out, seen); err != nil {
			return out, err
		}
		out.rewardKind = class.kind
		out.roleBoundWeapon = class.directWeapon
		out.boundSoul = seen["[ban tradable soul by disjoint]"]
	}
	return out, nil
}

// PackageOpenCn115.ParseSelection and PvfSelectionTable.RequiredCount:
// the script determines how many little-endian template IDs follow the
// category. Zero means the complete category. No avatar options are
// accepted by this path. After the IDs require a zero option count,
// a zero terminator and exactly the remaining eight-byte alignment.
func (plan singleSelection) choices(p []byte) (int, []int, error) {
	if len(p) < 16 {
		return 0, nil, fmt.Errorf("short selection envelope")
	}
	for i, g := range plan.groups {
		if g.Category != p[6] || g.Subcategory != p[7] {
			continue
		}
		n := int(plan.mode)
		if n == 0 {
			n = len(g.Rows)
		}
		end := 8 + 4*n
		if n < 1 || n > 255 || n > len(g.Rows) || n > 1 && g.Group == "[avatar]" || len(p) != (end+2+7)&^7 {
			return 0, nil, fmt.Errorf("invalid selection count or length")
		}
		for _, b := range p[end:] {
			if b != 0 {
				return 0, nil, fmt.Errorf("unexpected selection option or padding")
			}
		}
		available := make(map[uint32]int, len(g.Rows))
		for j, row := range g.Rows {
			available[uint32(row[0])] = j
		}
		indices := make([]int, n)
		for j := range indices {
			id := binary.LittleEndian.Uint32(p[8+4*j:])
			ordinal, ok := available[id]
			if !ok {
				return 0, nil, fmt.Errorf("chosen reward is absent or repeated in selection category")
			}
			delete(available, id)
			indices[j] = ordinal
		}
		return i, indices, nil
	}
	return 0, nil, fmt.Errorf("invalid selection category")
}

type selectionSource struct {
	index     *sql.DB
	tickets   *catalog.UpgradeTicketCatalog
	equipment *catalog.PVFEquipmentLookup
}

func (src selectionSource) check(ctx context.Context, item catalog.Item) error {
	// items.sha covers the serialized cache blob, whereas Script.SHA256
	// covers the original cells. The archive verifies the blob on read.
	// The index uses lower-case PVF keys, but equipment.lst retains e.g.
	// gunBlader, demonicLancer and imperialKnight in the same archive.
	var match bool
	err := src.index.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM items i JOIN item d ON i.id=d.id
        WHERE i.id=? AND i.kind=? AND i.stackable=? AND i.source=? COLLATE NOCASE AND i.stack_limit=? AND i.durability=?
        AND d.type=i.kind AND d.level=? AND (SELECT value FROM meta WHERE key='source')=?)`,
		item.ID, item.Kind, item.Stackable, item.Source.Path, item.StackLimit, item.Durability, item.MinimumLevel, src.tickets.Source.Checksum).Scan(&match)
	if err != nil {
		return err
	}
	if !match {
		return fmt.Errorf("selection script and item index differ")
	}
	return nil
}

func (src selectionSource) load(ctx context.Context, template uint32, level byte) (singleSelection, error) {
	box, ok := src.tickets.StackableDef(template)
	if !ok || !box.Stackable || box.ID != template || box.Kind != "[booster selection]" {
		return singleSelection{}, fmt.Errorf("invalid selection box")
	}
	if int32(level) < box.MinimumLevel {
		return singleSelection{}, fmt.Errorf("selection minimum level not reached")
	}
	if err := src.check(ctx, box); err != nil {
		return singleSelection{}, err
	}
	switch template {
	case characters.AbyssScaleBox, 10327013, 10327014, 10327015, 10327018, fateOrbSelection, fateOrbSelectionSummer:
		return parseExchangeSelection(box)
	}
	if heldSelectionKind(template) {
		return parseHeldSelection(box)
	}
	if class := classSelectorFor(box.Source, src.tickets); class != nil {
		return parseSelectionScript(box.Source, 0, class)
	}
	return parseSingleSelection(box.Source)
}

func (src selectionSource) reward(ctx context.Context, template uint32, plan singleSelection, group, ordinal int) (characters.BoosterReward, error) {
	var empty characters.BoosterReward
	g := plan.groups[group]
	row := g.Rows[ordinal]
	out := characters.BoosterReward{Template: uint32(row[0]), Count: uint32(row[1])}
	if out.Template == template {
		return empty, fmt.Errorf("recursive selection choice")
	}
	stack := g.Group == "[stackable]" || g.Group == "[etc]"
	var def catalog.Item
	var ok bool
	if stack {
		def, ok = src.tickets.StackableDef(out.Template)
		// Summer crests are listed as [etc] but are individual [charm]
		// equipment. Never turn an arbitrary unresolved stack into gear.
		if !ok && g.Group == "[etc]" && plan.mode == 1 && len(plan.groups) == 1 && out.Count == 1 &&
			!src.tickets.HasStackable(out.Template) {
			def, ok = src.equipment.Item(out.Template)
			if !ok || def.Kind != "[charm]" || def.Durability == 0 {
				return empty, fmt.Errorf("selection reward type mismatch")
			}
			g.Group, stack = "[equipment]", false
		}
	} else {
		def, ok = src.equipment.Item(out.Template)
	}
	if !ok || def.ID != out.Template || def.Stackable != stack || plan.rewardKind != "" && def.Kind != plan.rewardKind {
		return empty, fmt.Errorf("selection reward type mismatch")
	}
	switch g.Group {
	case "[avatar]":
		_, supported := avatarPartKinds[def.Kind]
		if !supported || out.Count != 1 || (row[2] != 3 && row[2] != 4) || row[3] != 0 {
			return empty, fmt.Errorf("unsupported selection avatar flags")
		}
		options, err := catalog.AvatarOptions(def.Source, nil)
		if err != nil || len(options) != 1 || options[0] != 0 {
			return empty, fmt.Errorf("avatar requires an explicit ability")
		}
		var matches bool
		err = src.index.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM package_entry WHERE container_id=?
            AND source='avatar' AND group_index=? AND ordinal=? AND item_id=? AND count=1 AND extra=?)`,
			template, group, ordinal, out.Template, fmt.Sprintf("%d,0", row[2])).Scan(&matches)
		if err != nil {
			return empty, err
		}
		if !matches {
			return empty, fmt.Errorf("avatar selection index mismatch")
		}
		out.Avatar = true
	case "[equipment]":
		if err := heldEquipmentReward(template, g, ordinal, def); err != nil {
			return empty, err
		}
		if out.Count != 1 {
			return empty, fmt.Errorf("selection needs multiple equipment instances")
		}
		switch def.Kind {
		case "[primer]", "[oath]":
			if template != 490043204 && template != 490043206 {
				return empty, fmt.Errorf("unsupported selection equipment owner")
			}
			out.Durability = def.Durability
		case "[title name]", "[weapon]", "[coat]", "[shoulder]", "[pants]", "[shoes]", "[waist]",
			"[amulet]", "[wrist]", "[ring]", "[support]", "[magic stone]", "[earring]", "[charm]":
			out.Durability = def.Durability
			out.BoundSoul = plan.boundSoul
		default:
			return empty, fmt.Errorf("unsupported selection equipment owner")
		}
	case "[etc]", "[stackable]":
		// Only known stack types with a sourced inventory page.
		switch def.Kind {
		case "[etc]", "[waste]", "[enchant waste]", "[auto enchant]", "[material]", "[material expert job]",
			"[booster]", "[booster selection]", "[dye]", "[usable cera package]", "[avatar emblem]":
		default:
			return empty, fmt.Errorf("unsupported selection stack owner")
		}
		out.SlotMin, out.SlotMax, ok = characters.StackableSlotRange(def.Kind)
		if !ok || out.Count > catalog.EffectiveStackLimit(def.StackLimit) {
			return empty, fmt.Errorf("invalid selection reward stack")
		}
		out.Stackable, out.StackLimit = true, def.StackLimit
	default:
		return empty, fmt.Errorf("unsupported selection group")
	}
	if err := src.check(ctx, def); err != nil {
		return empty, err
	}
	return out, nil
}

// openSingleSelection handles the application-layer format first observed
// on the forest weapon avatar and amplification support selectors.
func openSingleSelection(store *characters.Store, role characters.Role, template uint32, p []byte, index *sql.DB,
	tickets *catalog.UpgradeTicketCatalog, equipment *catalog.PVFEquipmentLookup, activity ...bool,
) (characters.Item, []characters.BoosterGranted, error) {
	var empty characters.Item
	if store == nil || role.ID <= 0 || index == nil || tickets == nil || !permanentItems || !tickets.Source.PermanentItems {
		return empty, nil, fmt.Errorf("single selection unavailable")
	}
	if len(p) < 16 || binary.LittleEndian.Uint32(p[2:6]) != 1 {
		return empty, nil, fmt.Errorf("invalid single selection envelope")
	}
	slot := binary.LittleEndian.Uint16(p)
	first, last, ok := characters.StackableSlotRange("[booster selection]")
	if !ok || slot < first || slot > last {
		return empty, nil, fmt.Errorf("invalid selection slot")
	}
	ctx := context.Background()
	src := selectionSource{index, tickets, equipment}
	if len(activity) > 0 && activity[0] && isMiracleSelector(template) {
		return src.openMiracleSelection(ctx, store, role, template, p, len(activity) > 1 && activity[1])
	}
	plan, err := src.load(ctx, template, role.Level)
	if err != nil {
		return empty, nil, err
	}
	if heldFixedAvatarSelection(template) {
		p, err = normalizeHeldFixedAvatar(p)
		if err != nil {
			return empty, nil, err
		}
	}
	group, ordinals, err := plan.choices(p)
	if err != nil {
		return empty, nil, err
	}
	rewards := make([]characters.BoosterReward, 0, len(ordinals))
	for _, ordinal := range ordinals {
		reward, err := src.reward(ctx, template, plan, group, ordinal)
		if err != nil {
			return empty, nil, err
		}
		if err := src.heldSelectionRole(role, template, reward.Template); err != nil {
			return empty, nil, err
		}
		if plan.roleBoundWeapon {
			if err := src.checkSoulWeaponProfession(role, reward.Template); err != nil {
				return empty, nil, err
			}
		}
		rewards = append(rewards, reward)
	}
	if template == 490043200 || template == 490720121 {
		if len(rewards) != 1 {
			return empty, nil, fmt.Errorf("invalid held reward count")
		}
		def, ok := src.equipment.Item(rewards[0].Template)
		if !ok {
			return empty, nil, fmt.Errorf("missing held reward")
		}
		return store.UseSelection567(ctx, role.ID, slot, template, def)
	}
	return store.UseBooster(ctx, characters.BoosterUse{
		Role: role.ID, Slot: slot, Template: template, Count: 1,
		Origin:  fmt.Sprintf("selection:%d:%d", role.ID, time.Now().UnixNano()),
		Rewards: rewards,
	})
}
