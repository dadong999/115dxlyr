package catalog

import (
	"fmt"

	"dnflocal/internal/pvf"
)

type PassReward567 struct {
	Template, Count uint32
}

type PassMission567 struct {
	ID, Goal, Exp uint32
	Kind          string
}

type CharacterPass567 struct {
	ID, Job, Growth, Ticket, MinLevel uint32
	Name                              string
	ReselectLevel                     uint32
	LevelExp                          [40]uint32
	Rewards                           [2][40]PassReward567 // [free/premium][pass level - 1]
	Daily, Weekly                     []PassMission567     // weekly fixed mission first
}

const characterPassRoot567 = "live/else/chn/2026/0611_newcharacterpass/"

// LoadCharacterPasses567 binds both contracts to the event list. A pass
// item index is a template, not a priced Cera shop product.
func LoadCharacterPasses567(a *pvf.Archive) (map[uint32]CharacterPass567, error) {
	if a == nil {
		return nil, fmt.Errorf("missing character pass archive")
	}
	scripts, err := roadScripts(a, "event", map[uint32]string{
		802:  characterPassRoot567 + "breaker/newcharacterpassevent.evt",
		2698: characterPassRoot567 + "atinfighter/newcharacterpassevent.evt",
	})
	if err != nil {
		return nil, fmt.Errorf("character pass event index: %w", err)
	}
	out := make(map[uint32]CharacterPass567, 2)
	for _, id := range []uint32{802, 2698} {
		pass, err := parseCharacterPass567(id, scripts[id].Cells)
		if err != nil {
			return nil, fmt.Errorf("character pass %d: %w", id, err)
		}
		out[id] = pass
	}
	return out, nil
}

func parseCharacterPass567(id uint32, cells []pvf.Token) (CharacterPass567, error) {
	var empty CharacterPass567
	p := CharacterPass567{ID: id, MinLevel: 1, ReselectLevel: 30}
	var variant string
	switch id {
	case 802:
		p.Name, p.Job, p.Growth, p.Ticket, variant = "破浪者", 17, 1, 490719450, "00"
	case 2698:
		p.Name, p.Job, p.Growth, p.Ticket, variant = "女蓝拳使者", 14, 5, 490719451, "01"
	default:
		return empty, fmt.Errorf("unknown event")
	}
	if !roadInts(sectionCells(cells, "[grow type]"), int32(p.Job), int32(p.Growth)) ||
		!roadInts(sectionCells(cells, "[grow min level]"), int32(p.MinLevel)) ||
		!roadInts(sectionCells(cells, "[reselectable pass level]"), int32(p.ReselectLevel)) ||
		!roadInts(sectionCells(cells, "[pass item index]"), int32(p.Ticket), int32(p.Ticket), 0) {
		return empty, fmt.Errorf("invalid character, level or contract")
	}
	levels, err := textSingleBlock(cells, "pass level info")
	if err != nil || len(levels) != 2*len(p.LevelExp) {
		return empty, fmt.Errorf("incomplete pass levels")
	}
	for i := range p.LevelExp {
		if !roadInts(levels[2*i:2*i+2], int32(i+1), int32(i*500)) {
			return empty, fmt.Errorf("invalid threshold at level %d", i+1)
		}
		p.LevelExp[i] = uint32(levels[2*i+1].Value)
	}
	rewards, err := textSingleBlock(cells, "reward table")
	if err != nil || len(rewards) != 7*len(p.Rewards)*len(p.LevelExp) {
		return empty, fmt.Errorf("incomplete free or premium rewards")
	}
	for tier := range p.Rewards {
		for i := range p.Rewards[tier] {
			row := rewards[:7]
			rewards = rewards[7:]
			if !roadInts(row[:2], int32(tier), int32(i+1)) || row[2].Type != 0 || row[2].Value <= 2 ||
				row[3].Type != 0 || row[3].Value <= 0 || row[3].Value > 3000 ||
				!roadInts(row[4:5], int32(i+1)) || row[5].Type != 6 || row[5].Text != "NewChrPass_lettertitle_"+variant ||
				row[6].Type != 6 || row[6].Text != "NewChrPass_lettermsg_"+variant {
				return empty, fmt.Errorf("invalid reward tier %d level %d", tier, i+1)
			}
			p.Rewards[tier][i] = PassReward567{Template: uint32(row[2].Value), Count: uint32(row[3].Value)}
		}
	}
	// The two tracks share many templates, but their class-specific boxes
	// differ. Reject a mismatched row even when the surrounding mail is valid.
	delta := p.Ticket - 490719450
	for _, r := range [][3]uint32{
		{0, 1, 490719553}, {0, 2, 490719547}, {0, 3, 490719549}, {1, 1, 490719545},
		{1, 10, 490719568}, {1, 33, 490719570}, {1, 38, 490719570}, {1, 40, 490719551},
	} {
		if p.Rewards[r[0]][r[1]-1].Template != r[2]+delta {
			return empty, fmt.Errorf("incorrect class reward at tier %d level %d", r[0], r[1])
		}
	}
	if p.Rewards[1][4].Template != 490719572+5*delta {
		return empty, fmt.Errorf("incorrect level 5 premium reward")
	}
	for _, tag := range []string{"daily alter mission", "weekly alter mission"} {
		if rows, err := textSingleBlock(cells, tag); err != nil || len(rows) != 0 {
			return empty, fmt.Errorf("unexpected %s", tag)
		}
	}
	p.Daily, err = passMissions567(cells, "daily random mission", 4, []string{"Attendance", "DungeonClear_ProperLevel", "Use_Fatigue", "ClearEndkeeperOfOrder"})
	if err != nil {
		return empty, err
	}
	p.Weekly, err = passMissions567(cells, "weekly fixed mission", 5, []string{"Attendance"})
	if err != nil {
		return empty, err
	}
	random, err := passMissions567(cells, "weekly random mission", 5, []string{"Equipment_Disjoint", "DungeonClear_ProperLevel", "Kill_Monster", "Kill_BossMonster", "UseSkill_Cube"})
	if err != nil {
		return empty, err
	}
	for _, mission := range random {
		if mission.ID == p.Weekly[0].ID {
			return empty, fmt.Errorf("duplicate fixed weekly mission")
		}
	}
	p.Weekly = append(p.Weekly, random...)
	return p, nil
}

func passMissions567(cells []pvf.Token, tag string, stride int, kinds []string) ([]PassMission567, error) {
	rows, err := textSingleBlock(cells, tag)
	if err != nil || len(rows) != stride*len(kinds) {
		return nil, fmt.Errorf("incomplete %s", tag)
	}
	var fixed int32
	if tag == "weekly fixed mission" {
		fixed = 1
	}
	seen := make(map[int32]bool)
	out := make([]PassMission567, len(kinds))
	for i, kind := range kinds {
		r := rows[i*stride : (i+1)*stride]
		if r[0].Type != 0 || r[0].Value <= 0 || seen[r[0].Value] || r[1].Type != 6 || r[1].Text != kind ||
			r[2].Type != 0 || r[2].Value <= 0 || r[3].Type != 0 || r[3].Value <= 0 ||
			stride == 5 && !roadInts(r[4:], fixed) {
			return nil, fmt.Errorf("invalid %s at row %d", tag, i)
		}
		seen[r[0].Value] = true
		out[i] = PassMission567{ID: uint32(r[0].Value), Kind: r[1].Text, Goal: uint32(r[2].Value), Exp: uint32(r[3].Value)}
	}
	return out, nil
}

// CharacterPassTicketAllowed567 limits the two source-proven current ticket
// templates to their event's actual eligible career. Other products are not
// categorized as a pass by their names or display flags.
func CharacterPassTicketAllowed567(ticket uint32, job, growth, level byte) bool {
	switch ticket {
	case 490719450:
		return job == 17 && growth == 1 && level >= 1
	case 490719451:
		return job == 14 && growth == 5 && level >= 1
	default:
		return true
	}
}
