package catalog

import (
	"fmt"
	"math"
	"strings"

	"dnflocal/internal/pvf"
)

// ---------------------------------------------------------------------------
// Equipment metadata readers shared by avatar recast and inheritance.
// ---------------------------------------------------------------------------

type EquipmentMeta567 struct {
	ID         uint32
	Kind       string
	Grade      int
	Rarity     int
	MinLevel   int
	Jobs       []string
	Attach     string
	Categories []string
	Impossible []string
	HasMeta    bool
}

func tokenInt567(t pvf.Token) (int, bool) {
	switch t.Type {
	case 0:
		return int(t.Value), true
	case 2:
		return int(t.Number), true
	}
	return 0, false
}

func firstSectionInt567(cells []pvf.Token, tag string) (int, bool) {
	sec := section(cells, tag)
	if len(sec) == 0 {
		return 0, false
	}
	return tokenInt567(sec[0])
}

func allSectionTexts567(cells []pvf.Token, tag string) []string {
	sec := section(cells, tag)
	out := make([]string, 0, len(sec))
	for _, t := range sec {
		if t.Text != "" {
			out = append(out, t.Text)
		}
	}
	return out
}

func ReadEquipmentMeta567(tickets *UpgradeTicketCatalog, id uint32) (EquipmentMeta567, bool) {
	meta := EquipmentMeta567{ID: id}
	if tickets == nil || id == 0 {
		return meta, false
	}
	script, err := tickets.EquipmentScript(id)
	if err != nil {
		return meta, false
	}
	kindTokens := section(script.Cells, "[equipment type]")
	if len(kindTokens) == 0 || kindTokens[0].Text == "" {
		return meta, false
	}
	meta.Kind = kindTokens[0].Text
	meta.HasMeta = true
	if v, ok := firstSectionInt567(script.Cells, "[grade]"); ok {
		meta.Grade = v
	} else {
		meta.Grade = -1
	}
	if v, ok := firstSectionInt567(script.Cells, "[rarity]"); ok {
		meta.Rarity = v
	} else {
		meta.Rarity = -1
	}
	if v, ok := firstSectionInt567(script.Cells, "[minimum level]"); ok {
		meta.MinLevel = v
	}
	meta.Jobs = allSectionTexts567(script.Cells, "[usable job]")
	attach := allSectionTexts567(script.Cells, "[attach type]")
	if len(attach) > 0 {
		meta.Attach = attach[0]
	}
	meta.Categories = allSectionTexts567(script.Cells, "[item category]")
	meta.Impossible = allSectionTexts567(script.Cells, "[impossible contents]")
	return meta, true
}

func (m EquipmentMeta567) HasCategory(cat string) bool {
	for _, c := range m.Categories {
		if c == cat {
			return true
		}
	}
	return false
}

func (m EquipmentMeta567) AllowsJob(job string) bool {
	for _, j := range m.Jobs {
		if j == job || j == "[all]" {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Avatar ability catalog (skill/abilitydatas.dat)
// ---------------------------------------------------------------------------

type AvatarAbility567 struct {
	cases    map[int]map[byte]bool
	skillJob map[[2]int]string // key: identity*256 + option
}

func LoadAvatarAbility567(tokens []pvf.Token) (*AvatarAbility567, error) {
	out := &AvatarAbility567{cases: map[int]map[byte]bool{}, skillJob: map[[2]int]string{}}
	for i := 0; i < len(tokens); i++ {
		if tokens[i].Type != 3 || tokens[i].Text != "[ability case]" {
			continue
		}
		i++
		if i >= len(tokens) || tokens[i].Type != 0 {
			return nil, fmt.Errorf("missing avatar ability case identity")
		}
		identity := int(tokens[i].Value)
		options := map[byte]bool{}
		if _, dup := out.cases[identity]; dup {
			return nil, fmt.Errorf("duplicate avatar ability case")
		}
		out.cases[identity] = options
		for i++; i < len(tokens) && tokens[i].Type != 3; {
			if tokens[i].Type != 0 || tokens[i].Value < 0 || tokens[i].Value > 255 || i+3 >= len(tokens) ||
				tokens[i+1].Type != 6 || tokens[i+2].Type != 6 {
				return nil, fmt.Errorf("invalid avatar ability option")
			}
			option := byte(tokens[i].Value)
			skill := tokens[i+1].Text == "[SKILL_LEVEL]"
			n := 4
			if skill {
				n = 5
			}
			if i+n > len(tokens) {
				return nil, fmt.Errorf("invalid avatar ability values")
			}
			for k := i + 3; k < i+n; k++ {
				if tokens[k].Type != 0 && tokens[k].Type != 2 {
					return nil, fmt.Errorf("invalid avatar ability values")
				}
			}
			if options[option] {
				return nil, fmt.Errorf("duplicate avatar ability option")
			}
			options[option] = true
			if skill {
				out.skillJob[[2]int{identity, int(option)}] = tokens[i+2].Text
			}
			i += n
		}
		if i >= len(tokens) || tokens[i].Type != 3 || tokens[i].Text != "[/ability case]" {
			return nil, fmt.Errorf("unterminated avatar ability case")
		}
	}
	return out, nil
}

func (a *AvatarAbility567) IsFixed(identity int) bool {
	opts, ok := a.cases[identity]
	return ok && len(opts) == 0
}

func (a *AvatarAbility567) Allows(identity int, option byte, job string) bool {
	opts, ok := a.cases[identity]
	if !ok || !opts[option] {
		return false
	}
	if job != "" {
		if need, exists := a.skillJob[[2]int{identity, int(option)}]; exists && need != "[all]" {
			return need == job
		}
	}
	return true
}

// AvatarOptionAllowed567 mirrors PvfAvatarOptions.Allows.
func AvatarOptionAllowed567(cells []pvf.Token, option byte, abilities *AvatarAbility567, job string) (bool, error) {
	// Locate [ability case index].
	caseIdentity := -1
	for i := 0; i < len(cells); i++ {
		if cells[i].Type == 3 && cells[i].Text == "[ability case index]" {
			j := i + 1
			lastNumeric := -1
			for j < len(cells) && cells[j].Type != 3 {
				if cells[j].Type == 0 {
					lastNumeric = int(cells[j].Value)
				}
				j++
			}
			if lastNumeric < 0 {
				return false, fmt.Errorf("invalid avatar ability case reference")
			}
			caseIdentity = lastNumeric
			break
		}
	}
	if caseIdentity >= 0 {
		if abilities == nil {
			return false, fmt.Errorf("avatar ability case requires shared PVF definition")
		}
		return abilities.Allows(caseIdentity, option, job) || option == 0 && abilities.IsFixed(caseIdentity), nil
	}
	// Locate [avatar select ability].
	start := -1
	for i := 0; i < len(cells); i++ {
		if cells[i].Type == 3 && cells[i].Text == "[avatar select ability]" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return option == 0, nil
	}
	end := len(cells)
	for i := start; i < len(cells); i++ {
		if cells[i].Type == 3 && cells[i].Text == "[/avatar select ability]" {
			end = i
			break
		}
	}
	body := cells[start:end]
	if len(body) == 0 {
		return option == 0, nil
	}
	allowed := map[byte]bool{}
	for i := 0; i < len(body); i += 4 {
		if i+4 > len(body) {
			if len(allowed) > 0 {
				break
			}
			return false, fmt.Errorf("invalid avatar ability entry")
		}
		opt, ok := tokenInt567(body[i])
		if !ok || opt < 0 || opt > 255 || body[i+1].Type != 6 || body[i+2].Type != 6 {
			return false, fmt.Errorf("invalid avatar ability entry")
		}
		n := 4
		if body[i+1].Text == "[SKILL_LEVEL]" {
			n = 5
		}
		if i+n > len(body) {
			return false, fmt.Errorf("invalid avatar ability values")
		}
		for k := i + 3; k < i+n; k++ {
			if body[k].Type != 0 && body[k].Type != 2 {
				return false, fmt.Errorf("invalid avatar ability values")
			}
		}
		if job == "" || n != 5 || body[i+2].Text == "[all]" || body[i+2].Text == job {
			allowed[byte(opt)] = true
		}
		i = i + n - 4
	}
	return allowed[option] || option == 0 && false, nil
}

func avatarHasNoSelection567(cells []pvf.Token, abilities *AvatarAbility567) bool {
	for i := 0; i < len(cells); i++ {
		if cells[i].Type == 3 && cells[i].Text == "[ability case index]" {
			last := -1
			for j := i + 1; j < len(cells) && cells[j].Type != 3; j++ {
				if cells[j].Type == 0 {
					last = int(cells[j].Value)
				}
			}
			return last >= 0 && abilities != nil && abilities.IsFixed(last)
		}
	}
	start := -1
	for i := 0; i < len(cells); i++ {
		if cells[i].Type == 3 && cells[i].Text == "[avatar select ability]" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return true
	}
	for i := start; i < len(cells); i++ {
		if cells[i].Type == 3 && cells[i].Text == "[/avatar select ability]" {
			return i == start
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// C202 avatar disjoint catalog
// ---------------------------------------------------------------------------

var AvatarDisjointGrades567 = [...]int{2, 3, 4, 7, 8}

type AvatarDisjoint567Catalog struct {
	Rolls map[int][][5]int
	Pools map[int][]uint32
}

func LoadAvatarDisjoint567Catalog(a *pvf.Archive, emblems *Emblem567Catalog) (*AvatarDisjoint567Catalog, error) {
	if a == nil || emblems == nil {
		return nil, fmt.Errorf("avatar disjoint catalog requires emblem catalog")
	}
	tokens, err := a.Tokens("etc/emblem/avatardisjoint_chn.etc")
	if err != nil {
		return nil, err
	}
	if len(tokens) < 8 || tokens[0].Type != 3 || tokens[0].Text != "[avatar disjoint info]" ||
		tokens[len(tokens)-1].Type != 3 || tokens[len(tokens)-1].Text != "[/avatar disjoint info]" ||
		(len(tokens)-2)%6 != 0 {
		return nil, fmt.Errorf("invalid CN avatar disjoint table")
	}
	rolls := map[int][][5]int{}
	for i := 1; i < len(tokens)-1; i += 6 {
		vals := [6]int{}
		for j := 0; j < 6; j++ {
			t := tokens[i+j]
			if t.Type != 0 || t.Value < 0 {
				return nil, fmt.Errorf("invalid CN avatar disjoint token")
			}
			vals[j] = int(t.Value)
		}
		grade := vals[0]
		weights := [5]int{vals[1], vals[2], vals[3], vals[4], vals[5]}
		if grade <= 0 {
			return nil, fmt.Errorf("invalid avatar disjoint grade")
		}
		sum := 0
		for _, w := range weights {
			sum += w
		}
		if sum != 100 {
			return nil, fmt.Errorf("invalid avatar disjoint weights")
		}
		rolls[grade] = append(rolls[grade], weights)
		if len(rolls[grade]) > 64 {
			return nil, fmt.Errorf("excessive avatar disjoint outputs")
		}
	}
	pools := map[int][]uint32{}
	for _, grade := range AvatarDisjointGrades567 {
		pool, err := emblems.ResolveCommonList(grade)
		if err != nil {
			return nil, fmt.Errorf("avatar disjoint pool %d: %w", grade, err)
		}
		pools[grade] = pool
	}
	return &AvatarDisjoint567Catalog{Rolls: rolls, Pools: pools}, nil
}

// ---------------------------------------------------------------------------
// C795 avatar recast catalog
// ---------------------------------------------------------------------------

type AvatarRecastTarget567 struct {
	Item   uint32
	Weight int
}

type AvatarRecastPart567 struct {
	Job          string
	Type         string
	Grade        int
	CloneItem    uint32
	Alternatives []AvatarRecastTarget567
}

type AvatarRecast567Catalog struct {
	Jobs     map[string]map[string]*AvatarRecastPart567
	abilities *AvatarAbility567
}

func LoadAvatarRecast567Catalog(a *pvf.Archive, tickets *UpgradeTicketCatalog) (*AvatarRecast567Catalog, error) {
	if a == nil || tickets == nil {
		return nil, fmt.Errorf("avatar recast catalog requires archive and tickets")
	}
	abilityTokens, err := a.Tokens("skill/abilitydatas.dat")
	if err != nil {
		return nil, err
	}
	abilities, err := LoadAvatarAbility567(abilityTokens)
	if err != nil {
		return nil, err
	}
	index, err := a.Tokens("etc/conversionavatar.etc")
	if err != nil {
		return nil, err
	}
	out := &AvatarRecast567Catalog{Jobs: map[string]map[string]*AvatarRecastPart567{}, abilities: abilities}
	metas := map[uint32]EquipmentMeta567{}
	meta := func(id uint32) (EquipmentMeta567, bool) {
		if m, ok := metas[id]; ok {
			return m, m.HasMeta
		}
		m, ok := ReadEquipmentMeta567(tickets, id)
		metas[id] = m
		return m, ok
	}
	for i := 0; i+1 < len(index); i += 2 {
		if index[i+1].Type != 6 || strings.TrimSpace(index[i+1].Text) == "" {
			return nil, fmt.Errorf("invalid conversion avatar list")
		}
		path := "etc/" + strings.ToLower(index[i+1].Text)
		if strings.Contains(path, "..") {
			return nil, fmt.Errorf("invalid conversion avatar path")
		}
		tokens, err := a.Tokens(path)
		if err != nil {
			return nil, err
		}
		job := ""
		grade := 0
		for j := 0; j < len(tokens); j++ {
			if tokens[j].Type == 3 && tokens[j].Text == "[character type]" && j+1 < len(tokens) && tokens[j+1].Type == 6 {
				job = tokens[j+1].Text
			}
			if tokens[j].Type == 3 && tokens[j].Text == "[grade]" && j+1 < len(tokens) {
				if v, ok := tokenInt567(tokens[j+1]); ok {
					grade = v
				}
			}
		}
		if job == "" || grade != 3 {
			return nil, fmt.Errorf("unestablished conversion avatar grade/job in %s", path)
		}
		parts := map[string]*AvatarRecastPart567{}
		for j := 0; j < len(tokens); j++ {
			t := tokens[j]
			if t.Type != 3 || !strings.HasSuffix(t.Text, " avatar]") || strings.HasPrefix(t.Text, "[/") {
				continue
			}
			closeTag := "[/" + t.Text[1:]
			var nums []int
			k := j + 1
			for k < len(tokens) && !(tokens[k].Type == 3 && tokens[k].Text == closeTag) {
				if v, ok := tokenInt567(tokens[k]); ok {
					nums = append(nums, v)
				}
				k++
			}
			if k >= len(tokens) {
				return nil, fmt.Errorf("unclosed conversion avatar part %s", t.Text)
			}
			j = k
			if len(nums) < 3 || len(nums)%2 != 1 {
				return nil, fmt.Errorf("invalid recast output list in %s", t.Text)
			}
			cloneID := uint32(nums[0])
			cloneMeta, ok := meta(cloneID)
			if !ok || !strings.HasSuffix(cloneMeta.Kind, " avatar]") || !cloneMeta.AllowsJob(job) ||
				cloneMeta.Grade != grade || !cloneMeta.HasCategory("clear avatar") {
				return nil, fmt.Errorf("invalid recast clone %d in %s", cloneID, t.Text)
			}
			part := &AvatarRecastPart567{Job: job, Type: cloneMeta.Kind, Grade: grade, CloneItem: cloneID}
			totalWeight := 0
			for n := 1; n < len(nums); n += 2 {
				itemID := uint32(nums[n])
				weight := nums[n+1]
				tm, ok := meta(itemID)
				if !ok {
					// C# records missing alternatives and skips them.
					continue
				}
				if tm.Kind != cloneMeta.Kind || !tm.AllowsJob(job) || tm.Grade != grade || tm.HasCategory("clear avatar") {
					return nil, fmt.Errorf("recast target differs in job/part/grade: %d", itemID)
				}
				if weight <= 0 || weight > math.MaxInt32 {
					return nil, fmt.Errorf("invalid recast weight")
				}
				totalWeight += weight
				if totalWeight > math.MaxInt32 {
					return nil, fmt.Errorf("recast weight overflow")
				}
				part.Alternatives = append(part.Alternatives, AvatarRecastTarget567{Item: itemID, Weight: weight})
			}
			if _, dup := parts[part.Type]; dup {
				return nil, fmt.Errorf("repeated recast part %s", part.Type)
			}
			parts[part.Type] = part
		}
		if len(parts) == 0 {
			return nil, fmt.Errorf("missing recast profession parts")
		}
		if _, dup := out.Jobs[job]; dup {
			return nil, fmt.Errorf("duplicate recast profession %s", job)
		}
		out.Jobs[job] = parts
	}
	return out, nil
}

// Allows mirrors PvfAvatarRecastCatalog.Allows.
func (c *AvatarRecast567Catalog) Allows(part *AvatarRecastPart567, option uint16, tickets *UpgradeTicketCatalog) (bool, error) {
	if option > 255 {
		return false, nil
	}
	items := []uint32{part.CloneItem}
	for _, alt := range part.Alternatives {
		items = append(items, alt.Item)
	}
	for _, id := range items {
		script, err := tickets.EquipmentScript(id)
		if err != nil {
			return false, fmt.Errorf("missing avatar script %d", id)
		}
		ok, err := AvatarOptionAllowed567(script.Cells, byte(option), c.abilities, part.Job)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// ---------------------------------------------------------------------------
// C1722 equipment inheritance catalog
// ---------------------------------------------------------------------------

type InheritanceRange567 struct {
	Minimum, Maximum int
	Rarities         []int
}

type EquipmentInheritance567Catalog struct {
	Payments map[uint32]uint32
	Ranges   []InheritanceRange567
}

func LoadEquipmentInheritance567Catalog(a *pvf.Archive) (*EquipmentInheritance567Catalog, error) {
	if a == nil {
		return nil, fmt.Errorf("inheritance catalog requires archive")
	}
	tokens, err := a.Tokens("etc/equipmentupgradesystem.etc")
	if err != nil {
		return nil, err
	}
	start := -1
	for i, t := range tokens {
		if t.Type == 3 && t.Text == "[equip carving]" {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("missing batch inheritance carving section")
	}
	end := -1
	for i := start + 1; i < len(tokens); i++ {
		if tokens[i].Type == 3 && tokens[i].Text == "[/equip carving]" {
			end = i
			break
		}
	}
	if end <= start {
		return nil, fmt.Errorf("missing batch inheritance carving section end")
	}
	sec := tokens[start+1 : end]
	out := &EquipmentInheritance567Catalog{Payments: map[uint32]uint32{}}
	valuesAt := func(index int) []int {
		var vals []int
		for j := index + 1; j < len(sec) && sec[j].Type != 3; j++ {
			if v, ok := tokenInt567(sec[j]); ok {
				vals = append(vals, v)
			}
		}
		return vals
	}
	for i := 0; i < len(sec); i++ {
		if sec[i].Type != 3 {
			continue
		}
		tag := sec[i].Text
		if tag == "[material]" {
			vals := valuesAt(i)
			if len(vals) == 0 || len(vals)%2 != 0 {
				return nil, fmt.Errorf("invalid inheritance prices")
			}
			for j := 0; j < len(vals); j += 2 {
				id, price := vals[j], vals[j+1]
				if id < 0 || price < 1 {
					return nil, fmt.Errorf("invalid inheritance payment")
				}
				if _, dup := out.Payments[uint32(id)]; dup {
					return nil, fmt.Errorf("duplicate inheritance payment")
				}
				out.Payments[uint32(id)] = uint32(price)
			}
		}
		if tag == "[level range]" {
			i++
			if i >= len(sec) || sec[i].Type != 3 || sec[i].Text != "[level]" {
				return nil, fmt.Errorf("missing inheritance level")
			}
			levels := valuesAt(i)
			i += len(levels) + 1
			if i >= len(sec) || sec[i].Type != 3 || sec[i].Text != "[rarity]" {
				return nil, fmt.Errorf("missing inheritance rarity")
			}
			rarities := valuesAt(i)
			i += len(rarities) + 1
			if len(levels) != 2 || levels[0] < 1 || levels[1] < levels[0] || len(rarities) == 0 ||
				i+1 >= len(sec) || sec[i].Type != 3 || sec[i].Text != "[/rarity]" ||
				sec[i+1].Type != 3 || sec[i+1].Text != "[/level range]" {
				return nil, fmt.Errorf("invalid inheritance range")
			}
			seen := map[int]bool{}
			for _, r := range rarities {
				if r < 0 || seen[r] {
					return nil, fmt.Errorf("invalid inheritance rarity")
				}
				seen[r] = true
			}
			out.Ranges = append(out.Ranges, InheritanceRange567{Minimum: levels[0], Maximum: levels[1], Rarities: rarities})
			i++
		}
	}
	if len(out.Payments) == 0 || len(out.Ranges) == 0 {
		return nil, fmt.Errorf("empty inheritance catalog")
	}
	return out, nil
}

func (c *EquipmentInheritance567Catalog) Price(item uint32) (uint32, error) {
	p, ok := c.Payments[item]
	if !ok {
		return 0, fmt.Errorf("payment is not an inheritance alternative in the current PVF")
	}
	return p, nil
}

func firstJob567(allowed []string) byte {
	for i, token := range artifactJobs567 {
		for _, a := range allowed {
			if a == token || a == "[all]" {
				return byte(i)
			}
		}
	}
	return 18
}

func (c *EquipmentInheritance567Catalog) RequirePair(a, b EquipmentMeta567) error {
	ra, err := c.requireOne(a)
	if err != nil {
		return err
	}
	rb, err := c.requireOne(b)
	if err != nil {
		return err
	}
	if ra.Kind != rb.Kind || ra.Kind == "[weapon]" && firstJob567(ra.Jobs) != firstJob567(rb.Jobs) {
		return fmt.Errorf("inheritance requires matching parts and weapon profession")
	}
	return nil
}

func (c *EquipmentInheritance567Catalog) requireOne(m EquipmentMeta567) (EquipmentMeta567, error) {
	if !m.HasMeta {
		return m, fmt.Errorf("missing equipment rule")
	}
	inRange := false
	for _, r := range c.Ranges {
		if m.MinLevel < r.Minimum || m.MinLevel > r.Maximum {
			continue
		}
		for _, rar := range r.Rarities {
			if rar == m.Rarity {
				inRange = true
				break
			}
		}
	}
	if !inRange {
		return m, fmt.Errorf("equipment is outside the current inheritance ranges")
	}
	if m.Attach != "[trade]" && m.Attach != "[sealing]" {
		return m, fmt.Errorf("tradable inheritance equipment is not supported")
	}
	for _, v := range m.Impossible {
		switch v {
		case "succession", "upgrade", "amplify upgrade", "separate upgrade", "enchant upgrade":
			return m, fmt.Errorf("PVF prohibits inheritance or its transferred enhancements")
		}
	}
	return m, nil
}
