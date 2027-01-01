package catalog

import (
	"slices"
	"testing"

	"dnflocal/internal/pvf"
)

func TestCharacterPass567Catalog(t *testing.T) {
	if got, err := LoadCharacterPasses567(nil); err == nil || got != nil {
		t.Fatal("accepted missing event archive")
	}
	a := ascension567Cache(t)
	passes, err := LoadCharacterPasses567(a)
	if err != nil || len(passes) != 2 {
		t.Fatal("load character passes", err)
	}
	for _, tc := range []struct {
		id, job, growth, ticket, first, last uint32
		name                                 string
	}{
		{802, 17, 1, 490719450, 490719553, 490719551, "破浪者"},
		{2698, 14, 5, 490719451, 490719554, 490719552, "女蓝拳使者"},
	} {
		p := passes[tc.id]
		if p.ID != tc.id || p.Job != tc.job || p.Growth != tc.growth || p.Ticket != tc.ticket || p.Name != tc.name || p.MinLevel != 1 || p.ReselectLevel != 30 {
			t.Fatal("wrong character binding", tc.id)
		}
		if p.LevelExp[0] != 0 || p.LevelExp[29] != 14500 || p.LevelExp[39] != 19500 ||
			p.Rewards[0][0] != (PassReward567{tc.first, 1}) || p.Rewards[0][39] != (PassReward567{490719582, 8}) ||
			p.Rewards[1][1] != (PassReward567{10362429, 3000}) || p.Rewards[1][39] != (PassReward567{tc.last, 1}) {
			t.Fatal("wrong level or tier", tc.id)
		}
		if !slices.Equal(p.Daily, []PassMission567{
			{1, 1, 100, "Attendance"}, {5, 4, 100, "DungeonClear_ProperLevel"},
			{11, 30, 100, "Use_Fatigue"}, {18, 8, 200, "ClearEndkeeperOfOrder"},
		}) || !slices.Equal(p.Weekly, []PassMission567{
			{1, 5, 2000, "Attendance"}, {3, 9, 1000, "Equipment_Disjoint"}, {4, 10, 1000, "DungeonClear_ProperLevel"},
			{5, 150, 1000, "Kill_Monster"}, {6, 10, 1000, "Kill_BossMonster"}, {19, 100, 1000, "UseSkill_Cube"},
		}) {
			t.Fatal("wrong missions", p.Daily, p.Weekly)
		}
	}
}

func TestCharacterPass567RejectsMismatchedSource(t *testing.T) {
	cells, err := ascension567Cache(t).Tokens(characterPassRoot567 + "breaker/newcharacterpassevent.evt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseCharacterPass567(2698, cells); err == nil {
		t.Fatal("cross-event assignment accepted")
	}
	for _, tc := range []struct {
		tag    string
		offset int
		fake   pvf.Token
	}{
		{"[grow type]", 1, pvf.Token{Value: 14}},
		{"[pass item index]", 1, pvf.Token{Value: 490719451}},
		{"[pass level info]", 4, pvf.Token{Value: 0}},
		{"[reward table]", 1, pvf.Token{Value: 1}},
		{"[reward table]", 3, pvf.Token{Value: 490719554}},
		{"[reward table]", 4, pvf.Token{Value: 0}},
		{"[reward table]", 5, pvf.Token{Value: 2}},
		{"[daily random mission]", 5, pvf.Token{Value: 1}},
		{"[weekly fixed mission]", 5, pvf.Token{Value: 0}},
		{"[weekly random mission]", 2, pvf.Token{Type: 6, Text: "Attendance"}},
		{"[weekly random mission]", 4, pvf.Token{Value: -1}},
		{"[/weekly random mission]", 0, pvf.Token{Type: 3, Text: "[/weekly alter mission]"}},
	} {
		i := slices.IndexFunc(cells, func(t pvf.Token) bool { return t.Type == 3 && t.Text == tc.tag })
		if i < 0 {
			t.Fatal(tc.tag)
		}
		bad := slices.Clone(cells)
		bad[i+tc.offset] = tc.fake
		if _, err := parseCharacterPass567(802, bad); err == nil {
			t.Fatalf("accepted mutated %s + %d", tc.tag, tc.offset)
		}
	}
}

func TestCharacterPassTicketEligibility567(t *testing.T) {
	for job := byte(0); job < 18; job++ {
		for growth := byte(0); growth < 16; growth++ {
			if CharacterPassTicketAllowed567(490719450, job, growth, 115) != (job == 17 && growth == 1) {
				t.Fatal(job, growth)
			}
			if CharacterPassTicketAllowed567(490719451, job, growth, 115) != (job == 14 && growth == 5) {
				t.Fatal(job, growth)
			}
			if !CharacterPassTicketAllowed567(1234, job, growth, 115) {
				t.Fatal("unrelated product")
			}
		}
	}
}
