package catalog

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"dnflocal/internal/pvf"
)

const emblemSystemPrefix = "live/else/chn/common/emblemremodel/symbolemblemsystem/"

type Emblem567Group struct {
	Index  int
	Colors []string
	Grades map[int][]uint32
}

type Emblem567Material struct {
	Item  uint32
	Count uint32
}

type Emblem567Chance struct {
	Grade  int
	Weight int
}

type Emblem567Upgrade struct {
	Grade       int
	Cost        Emblem567Material
	Replacement *Emblem567Material
	Results     []Emblem567Chance
}

type Emblem567Guarantee struct {
	Grade     int
	NextGrade int
	Points    [2]int
}

type Emblem567Disjoint struct {
	Rarity  int
	Item    uint32
	Minimum int
	Maximum int
}

type emblemGroupRef struct {
	group Emblem567Group
	grade int
}

// Emblem567Catalog mirrors the CN PvfEmblemUpgradeCatalog plus its emblem
// list tables. All data comes from the script cache and its CTP artifacts.
type Emblem567Catalog struct {
	Source      pvf.ArchiveSnapshot
	Groups      []Emblem567Group
	Normal      []Emblem567Upgrade
	Special     []Emblem567Upgrade
	Guarantees  []Emblem567Guarantee
	Disjoint    []Emblem567Disjoint
	index       map[uint32]emblemGroupRef
	lists       map[int][]emblemList567Group
	archive     *pvf.Archive
	scriptCache map[string][]pvf.Token
}

type emblemList567Group struct {
	Job    string
	Growth int
	Items  []uint32
}

func ctpRoots(t pvf.CompiledTable, name string) []pvf.CompiledRecord {
	var out []pvf.CompiledRecord
	for _, r := range t.Records {
		if r.Name == name && r.Parent == -1 {
			out = append(out, r)
		}
	}
	return out
}

func ctpChildren(t pvf.CompiledTable, parent pvf.CompiledRecord, name string) ([]pvf.CompiledRecord, error) {
	var out []pvf.CompiledRecord
	for _, ref := range parent.References {
		if ref.Name != name {
			continue
		}
		for _, idx := range ref.Records {
			if idx < 0 || idx >= len(t.Records) {
				return nil, fmt.Errorf("ctp %s: child index out of range", name)
			}
			child := t.Records[idx]
			if child.Parent != parent.Index || child.Name != name {
				return nil, fmt.Errorf("ctp %s: broken child ownership", name)
			}
			out = append(out, child)
		}
	}
	return out, nil
}

func ctpOnly(t pvf.CompiledTable, parent pvf.CompiledRecord, name string) (pvf.CompiledRecord, error) {
	rows, err := ctpChildren(t, parent, name)
	if err != nil {
		return pvf.CompiledRecord{}, err
	}
	if len(rows) != 1 {
		return pvf.CompiledRecord{}, fmt.Errorf("missing/duplicate %s", name)
	}
	return rows[0], nil
}

func ctpInt(c pvf.CompiledCell) (int64, error) {
	switch c.Type {
	case 4, 5:
		n := c.Number
		if n == math.Trunc(n) && n >= math.MinInt32 && n <= math.MaxUint32 {
			return int64(n), nil
		}
	case 3:
		return int64(c.Byte), nil
	}
	return 0, fmt.Errorf("expected exact integer cell (type %d)", c.Type)
}

func ctpOneInt(t pvf.CompiledTable, parent pvf.CompiledRecord, name string) (int64, error) {
	row, err := ctpOnly(t, parent, name)
	if err != nil {
		return 0, err
	}
	if len(row.Cells) != 1 {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return ctpInt(row.Cells[0])
}

func ctpCellsInts(cells []pvf.CompiledCell) ([]int64, error) {
	out := make([]int64, len(cells))
	for i, c := range cells {
		v, err := ctpInt(c)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// LoadEmblem567Catalog parses the current CN emblem tables from an archive
// whose script cache contains the CTP artifacts.
func LoadEmblem567Catalog(a *pvf.Archive) (*Emblem567Catalog, error) {
	if a == nil {
		return nil, fmt.Errorf("emblem catalog requires PVF archive")
	}
	out := &Emblem567Catalog{Source: a.Snapshot(), index: map[uint32]emblemGroupRef{}, lists: map[int][]emblemList567Group{}, archive: a, scriptCache: map[string][]pvf.Token{}}
	if err := out.loadGroups(); err != nil {
		return nil, err
	}
	if err := out.loadUpgrades(); err != nil {
		return nil, err
	}
	if err := out.loadDisjoint(); err != nil {
		return nil, err
	}
	if err := out.loadLists(); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Emblem567Catalog) loadGroups() error {
	table, err := c.archive.CachedCompiledTable(emblemSystemPrefix + "emblemgroup.ctp")
	if err != nil {
		return err
	}
	for _, root := range ctpRoots(table, "[emblem group]") {
		grades := map[int][]uint32{}
		gradeRows, err := ctpChildren(table, root, "[grade list]")
		if err != nil {
			return err
		}
		for _, row := range gradeRows {
			grade, err := ctpOneInt(table, row, "[grade]")
			if err != nil {
				return err
			}
			listRow, err := ctpOnly(table, row, "[list]")
			if err != nil {
				return err
			}
			items, err := ctpCellsInts(listRow.Cells)
			if err != nil {
				return err
			}
			if grade <= 0 || len(items) == 0 {
				return fmt.Errorf("CN emblem: invalid group grade")
			}
			ids := make([]uint32, len(items))
			for i, v := range items {
				if v <= 0 || v > math.MaxUint32 {
					return fmt.Errorf("CN emblem: invalid group item")
				}
				ids[i] = uint32(v)
			}
			if _, dup := grades[int(grade)]; dup {
				return fmt.Errorf("CN emblem: duplicate grade")
			}
			grades[int(grade)] = ids
		}
		colorRow, err := ctpOnly(table, root, "[avatar emblem target type]")
		if err != nil {
			return err
		}
		var colors []string
		for _, cell := range colorRow.Cells {
			if cell.Text == "" {
				return fmt.Errorf("CN emblem: missing color")
			}
			colors = append(colors, cell.Text)
		}
		if len(colors) == 0 || len(grades) == 0 {
			return fmt.Errorf("CN emblem: empty group")
		}
		group := Emblem567Group{Index: root.Index, Colors: colors, Grades: grades}
		c.Groups = append(c.Groups, group)
		for grade, ids := range grades {
			for _, id := range ids {
				if old, ok := c.index[id]; ok && (old.group.Index != group.Index || old.grade != grade) {
					return fmt.Errorf("CN emblem: ambiguous emblem group")
				}
				c.index[id] = emblemGroupRef{group: group, grade: grade}
			}
		}
	}
	if len(c.Groups) == 0 {
		return fmt.Errorf("CN emblem: missing emblem groups")
	}
	return nil
}

func (c *Emblem567Catalog) loadUpgrades() error {
	table, err := c.archive.CachedCompiledTable(emblemSystemPrefix + "emblemupgradesystem.ctp")
	if err != nil {
		return err
	}
	readUpgrade := func(root pvf.CompiledRecord) (Emblem567Upgrade, error) {
		var up Emblem567Upgrade
		grade, err := ctpOneInt(table, root, "[grade]")
		if err != nil {
			return up, err
		}
		up.Grade = int(grade)
		costRow, err := ctpOnly(table, root, "[material]")
		if err != nil {
			return up, err
		}
		cost, err := readEmblemCost(costRow.Cells)
		if err != nil {
			return up, err
		}
		up.Cost = cost
		replRows, err := ctpChildren(table, root, "[replace material]")
		if err != nil {
			return up, err
		}
		if len(replRows) > 1 {
			return up, fmt.Errorf("CN emblem: duplicate replacement")
		}
		if len(replRows) == 1 {
			repl, err := readEmblemCost(replRows[0].Cells)
			if err != nil {
				return up, err
			}
			up.Replacement = &repl
		}
		probRows, err := ctpChildren(table, root, "[prob]")
		if err != nil {
			return up, err
		}
		total := 0
		seen := map[int]bool{}
		for _, row := range probRows {
			if len(row.Cells) != 2 {
				return up, fmt.Errorf("CN emblem: invalid probability row")
			}
			g, err := ctpInt(row.Cells[0])
			if err != nil {
				return up, err
			}
			w, err := ctpInt(row.Cells[1])
			if err != nil {
				return up, err
			}
			if g <= 0 || w < 0 || seen[int(g)] {
				return up, fmt.Errorf("CN emblem: invalid probability grade/weight")
			}
			seen[int(g)] = true
			total += int(w)
			up.Results = append(up.Results, Emblem567Chance{Grade: int(g), Weight: int(w)})
		}
		if len(up.Results) == 0 || total != 10000 {
			return up, fmt.Errorf("CN emblem: invalid probability total")
		}
		return up, nil
	}
	for _, root := range ctpRoots(table, "[guarantee upgrade]") {
		grade, err := ctpOneInt(table, root, "[grade]")
		if err != nil {
			return err
		}
		next, err := ctpOneInt(table, root, "[next grade]")
		if err != nil {
			return err
		}
		ptsRow, err := ctpOnly(table, root, "[point]")
		if err != nil {
			return err
		}
		if len(ptsRow.Cells) != 2 {
			return fmt.Errorf("CN emblem: invalid guarantee points")
		}
		p0, err := ctpInt(ptsRow.Cells[0])
		if err != nil {
			return err
		}
		p1, err := ctpInt(ptsRow.Cells[1])
		if err != nil {
			return err
		}
		if p0 <= 0 || p1 <= 0 {
			return fmt.Errorf("CN emblem: invalid guarantee points")
		}
		c.Guarantees = append(c.Guarantees, Emblem567Guarantee{Grade: int(grade), NextGrade: int(next), Points: [2]int{int(p0), int(p1)}})
	}
	for _, root := range ctpRoots(table, "[normal upgrade]") {
		up, err := readUpgrade(root)
		if err != nil {
			return err
		}
		c.Normal = append(c.Normal, up)
	}
	for _, root := range ctpRoots(table, "[special upgrade]") {
		up, err := readUpgrade(root)
		if err != nil {
			return err
		}
		c.Special = append(c.Special, up)
	}
	if len(c.Normal) == 0 || len(c.Special) == 0 || len(c.Guarantees) == 0 {
		return fmt.Errorf("CN emblem: missing upgrade rules")
	}
	if !uniqueUpgradeGrades(c.Normal) || !uniqueUpgradeGrades(c.Special) {
		return fmt.Errorf("CN emblem: duplicate upgrade grades")
	}
	return nil
}

func readEmblemCost(cells []pvf.CompiledCell) (Emblem567Material, error) {
	if len(cells) != 2 {
		return Emblem567Material{}, fmt.Errorf("CN emblem: invalid material")
	}
	item, err := ctpInt(cells[0])
	if err != nil || item <= 0 || item > math.MaxUint32 {
		return Emblem567Material{}, fmt.Errorf("CN emblem: invalid material item")
	}
	count, err := ctpInt(cells[1])
	if err != nil || count <= 0 || count > math.MaxUint32 {
		return Emblem567Material{}, fmt.Errorf("CN emblem: invalid material count")
	}
	return Emblem567Material{Item: uint32(item), Count: uint32(count)}, nil
}

func uniqueUpgradeGrades(list []Emblem567Upgrade) bool {
	seen := map[int]bool{}
	for _, up := range list {
		if seen[up.Grade] {
			return false
		}
		seen[up.Grade] = true
	}
	return true
}

func (c *Emblem567Catalog) loadDisjoint() error {
	table, err := c.archive.CachedCompiledTable(emblemSystemPrefix + "disjointemblem.ctp")
	if err != nil {
		return err
	}
	for _, root := range ctpRoots(table, "[disjoint result info]") {
		rarity, err := ctpOneInt(table, root, "[rarity]")
		if err != nil {
			return err
		}
		item, err := ctpOneInt(table, root, "[item index]")
		if err != nil {
			return err
		}
		valRow, err := ctpOnly(table, root, "[random value]")
		if err != nil {
			return err
		}
		if len(valRow.Cells) != 2 {
			return fmt.Errorf("CN emblem: invalid disjoint range")
		}
		lo, err := ctpInt(valRow.Cells[0])
		if err != nil {
			return err
		}
		hi, err := ctpInt(valRow.Cells[1])
		if err != nil {
			return err
		}
		if item <= 0 || item > math.MaxUint32 || lo < 0 || hi < lo {
			return fmt.Errorf("CN emblem: invalid disjoint rule")
		}
		c.Disjoint = append(c.Disjoint, Emblem567Disjoint{Rarity: int(rarity), Item: uint32(item), Minimum: int(lo), Maximum: int(hi)})
	}
	if len(c.Disjoint) == 0 {
		return fmt.Errorf("CN emblem: missing disjoint rules")
	}
	return nil
}

func (c *Emblem567Catalog) loadLists() error {
	tokens, err := c.archive.Tokens("etc/emblem/emblemlist_chn.lst")
	if err != nil {
		return err
	}
	if len(tokens)%2 != 0 {
		return fmt.Errorf("CN emblem: unpaired emblem list index")
	}
	for i := 0; i < len(tokens); i += 2 {
		if tokens[i].Type != 0 || tokens[i+1].Type != 6 {
			return fmt.Errorf("CN emblem: invalid emblem list index entry")
		}
		id := int(tokens[i].Value)
		path := "etc/emblem/" + strings.ToLower(tokens[i+1].Text)
		if id <= 0 || strings.Contains(path, "..") {
			return fmt.Errorf("CN emblem: invalid emblem list index")
		}
		if _, dup := c.lists[id]; dup {
			return fmt.Errorf("CN emblem: duplicate emblem list %d", id)
		}
		fileTokens, err := c.script(path)
		if err != nil {
			return fmt.Errorf("CN emblem list %d: %w", id, err)
		}
		groups, err := parseEmblemList567(fileTokens)
		if err != nil {
			return fmt.Errorf("CN emblem list %d: %w", id, err)
		}
		c.lists[id] = groups
	}
	return nil
}

func (c *Emblem567Catalog) script(path string) ([]pvf.Token, error) {
	if t, ok := c.scriptCache[path]; ok {
		return t, nil
	}
	t, err := c.archive.Tokens(path)
	if err != nil {
		return nil, err
	}
	c.scriptCache[path] = t
	return t, nil
}

func parseEmblemList567(tokens []pvf.Token) ([]emblemList567Group, error) {
	var out []emblemList567Group
	inGroup := false
	var cur emblemList567Group
	flush := func() error {
		if cur.Growth < 0 {
			return fmt.Errorf("invalid emblem profession")
		}
		if len(cur.Items) == 0 {
			return fmt.Errorf("empty emblem group")
		}
		out = append(out, cur)
		return nil
	}
	for i := 0; i < len(tokens); i++ {
		tk := tokens[i]
		if tk.Type != 3 {
			return nil, fmt.Errorf("unexpected emblem list data")
		}
		switch tk.Text {
		case "[group]":
			if inGroup {
				return nil, fmt.Errorf("nested emblem group")
			}
			inGroup = true
			cur = emblemList567Group{}
		case "[/group]":
			if !inGroup {
				return nil, fmt.Errorf("unmatched emblem group end")
			}
			if err := flush(); err != nil {
				return nil, err
			}
			inGroup = false
		case "[grow type]":
			if !inGroup || cur.Job != "" || i+2 >= len(tokens) || tokens[i+1].Type != 6 || tokens[i+2].Type != 0 {
				return nil, fmt.Errorf("invalid emblem profession")
			}
			cur.Job = tokens[i+1].Text
			cur.Growth = int(tokens[i+2].Value)
			if strings.TrimSpace(cur.Job) == "" || cur.Growth < 0 {
				return nil, fmt.Errorf("invalid emblem profession")
			}
			i += 2
		case "[item list]", "[input item list]":
			if !inGroup {
				return nil, fmt.Errorf("emblem item list outside group")
			}
			wantClose := "[/" + tk.Text[1:]
			isOutput := tk.Text == "[item list]"
			seen := map[uint32]bool{}
			for _, v := range cur.Items {
				seen[v] = true
			}
			j := i + 1
			for ; j < len(tokens) && tokens[j].Type == 0; j++ {
				id := uint32(tokens[j].Value)
				if id == 0 || id == math.MaxUint32 || isOutput && seen[id] {
					return nil, fmt.Errorf("invalid emblem item")
				}
				if isOutput {
					seen[id] = true
					cur.Items = append(cur.Items, id)
				}
			}
			if j >= len(tokens) || tokens[j].Type != 3 || tokens[j].Text != wantClose {
				return nil, fmt.Errorf("unclosed emblem item list")
			}
			i = j
		default:
			return nil, fmt.Errorf("unsupported emblem list field: %s", tk.Text)
		}
	}
	if inGroup || len(out) == 0 {
		return nil, fmt.Errorf("incomplete emblem lists")
	}
	return out, nil
}

// ResolveCommonList returns the shared output pool for a list id, matching
// PvfEmblemListCatalog.ResolveCommon.
func (c *Emblem567Catalog) ResolveCommonList(id int) ([]uint32, error) {
	groups, ok := c.lists[id]
	if !ok {
		return nil, fmt.Errorf("unknown emblem list")
	}
	seen := map[uint32]bool{}
	var out []uint32
	for _, g := range groups {
		if g.Growth != 0 || (g.Job != "" && g.Job != "common") {
			continue
		}
		for _, id := range g.Items {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("missing common emblem outputs")
	}
	return out, nil
}

func (c *Emblem567Catalog) FindEmblem(item uint32) (group Emblem567Group, grade int, ok bool) {
	ref, found := c.index[item]
	if !found {
		return Emblem567Group{}, 0, false
	}
	return ref.group, ref.grade, true
}

func (c *Emblem567Catalog) NormalUpgrade(grade int) (Emblem567Upgrade, bool) {
	for _, u := range c.Normal {
		if u.Grade == grade {
			return u, true
		}
	}
	return Emblem567Upgrade{}, false
}

func (c *Emblem567Catalog) SpecialUpgrade(grade int) (Emblem567Upgrade, bool) {
	for _, u := range c.Special {
		if u.Grade == grade {
			return u, true
		}
	}
	return Emblem567Upgrade{}, false
}

func (c *Emblem567Catalog) GuaranteeFor(grade int) (Emblem567Guarantee, bool) {
	for _, g := range c.Guarantees {
		if g.Grade == grade {
			return g, true
		}
	}
	return Emblem567Guarantee{}, false
}

func (c *Emblem567Catalog) DisjointRule(rarity int) (Emblem567Disjoint, bool) {
	for _, d := range c.Disjoint {
		if d.Rarity == rarity {
			return d, true
		}
	}
	return Emblem567Disjoint{}, false
}

// GuaranteeRates returns the guarantee grades sorted for stable N2909 order.
func (c *Emblem567Catalog) GuaranteeGrades() []int {
	out := make([]int, 0, len(c.Guarantees))
	for _, g := range c.Guarantees {
		out = append(out, g.Grade)
	}
	sort.Ints(out)
	return out
}
