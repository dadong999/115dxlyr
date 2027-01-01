package catalog

import "dnflocal/internal/pvf"

// The actual CN 56.7.15 guild coin script contains two type sections.
// The native item definition uses the last nonempty type, just as the old
// PvfStackableInventoryRules.Values did. Restrict this correction to the
// verified source, not every repeated tag in the catalog.
func guildCoinTaskType567(id uint32, s Script) ([]pvf.Token, bool) {
	if id != GuildCoinID || s.Path != "stackable/490011001/chn_490011648.stk" {
		return nil, false
	}
	var groups [][]pvf.Token
	for i, c := range s.Cells {
		if c.Type != 3 || c.Text != "[stackable type]" {
			continue
		}
		j := i + 1
		for j < len(s.Cells) && s.Cells[j].Type != 3 {
			j++
		}
		groups = append(groups, s.Cells[i+1:j])
	}
	if len(groups) != 2 || len(groups[0]) != 2 || len(groups[1]) != 2 {
		return nil, false
	}
	for i, w := range []string{"[material]", "[quest]"} {
		g := groups[i]
		if g[0].Type != 6 || g[0].Text != w || g[1].Type != 0 || g[1].Value != 0 {
			return nil, false
		}
	}
	return groups[1], true
}

func (t *UpgradeTicketCatalog) GuildCoinTaskSource567() bool {
	if t == nil {
		return false
	}
	s, e := t.StackableScript(GuildCoinID)
	if e != nil {
		return false
	}
	_, ok := guildCoinTaskType567(GuildCoinID, s)
	return ok
}
