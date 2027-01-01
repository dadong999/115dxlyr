package catalog

import (
	"testing"

	"dnflocal/internal/pvf"
)

func TestOathSeason567Gate(t *testing.T) {
	cells := []pvf.Token{
		{Type: 3, Text: "[season id]"}, {Value: 1},
		{Type: 3, Text: "[require minimum level]"}, {Value: 115},
		{Type: 3, Text: "[exp level chart]"},
		{Type: 3, Text: "[level]"}, {Value: 1}, {Type: 3, Text: "[acc exp]"}, {Value: 4999}, {Type: 3, Text: "[/level]"},
		{Type: 3, Text: "[/exp level chart]"},
		{Type: 3, Text: "[max oath acquisition count]"}, {Value: 1},
		{Type: 3, Text: "[oath equipment list]"}, {Value: 99999}, {Type: 3, Text: "[/oath equipment list]"},
		{Type: 3, Text: "[mist oath level reward]"},
		{Type: 3, Text: "[level]"}, {Value: 40}, {Type: 3, Text: "[bit mask]"}, {Value: 1}, {Type: 3, Text: "[reward]"}, {Value: 2}, {Value: 1}, {Type: 3, Text: "[/level]"},
		{Type: 3, Text: "[/mist oath level reward]"},
		{Type: 3, Text: "[penalty rule set]"},
		{Type: 3, Text: "[level]"}, {Value: 1}, {Value: 120},
		{Type: 3, Text: "[rule]"}, {Type: 3, Text: "[no]"}, {Value: 1}, {Type: 3, Text: "[default exp ratio]"}, {Value: 100},
		{Type: 3, Text: "[exp ratio]"}, {Value: 0}, {Value: 999999}, {Value: 100}, {Type: 3, Text: "[/exp ratio]"},
		{Type: 3, Text: "[/rule]"}, {Type: 3, Text: "[/level]"},
		{Type: 3, Text: "[/penalty rule set]"},
	}
	s, err := parseOathSeason567(cells)
	if err != nil || s.InitialLevel(114) != 0 || s.InitialLevel(115) != 1 || (OathSeason567{}).InitialLevel(115) != 0 {
		t.Fatalf("season entry %v %v", s, err)
	}
	for _, pos := range []int{1, 3, 8} {
		broken := append([]pvf.Token(nil), cells...)
		broken[pos] = pvf.Token{Value: -1}
		if _, err := parseOathSeason567(broken); err == nil {
			t.Fatalf("accepted malformed token %d", pos)
		}
	}
}
