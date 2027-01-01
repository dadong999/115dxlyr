package catalog

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"dnflocal/internal/pvf"
)

// ---------------------------------------------------------------------------
// CN115 收集箱目录 (C# Cn115CollectBoxHandler.Boxes, C1015/C1016/C1017/C1018)
// ---------------------------------------------------------------------------

const collectBoxPath = "localization/collectbox/collectboxinfo.etc"

// CollectBoxInfo mirrors the private BoxInfo record of the C# handler.
type CollectBoxInfo struct {
	Index      int
	Items      []uint32
	BaseExpiry time.Time
	HasBase    bool
}

// CollectBoxCatalog mirrors the box map the C# handler caches on first use.
type CollectBoxCatalog struct {
	Boxes []CollectBoxInfo
	byIdx map[int]int
}

// Find mirrors Boxes().TryGetValue.
func (c *CollectBoxCatalog) Find(index int) (CollectBoxInfo, bool) {
	if c == nil {
		return CollectBoxInfo{}, false
	}
	at, ok := c.byIdx[index]
	if !ok {
		return CollectBoxInfo{}, false
	}
	return c.Boxes[at], true
}

// MinIndex mirrors Boxes().Keys.Min(), used as the first-run selection
// fallback when no box holds a registered bead.
func (c *CollectBoxCatalog) MinIndex() int {
	if c == nil || len(c.Boxes) == 0 {
		return 0
	}
	return c.Boxes[0].Index
}

// ImportCollectBoxCatalog reads every [collect box info] block. It mirrors
// PvfSpecialFields.Blocks/Integer/Integers/Text: [index] must be a single
// integer, [visible item list] must be all integers (zero entries dropped) and
// [base expiration date] must be a single text token parsed with the invariant
// culture. A block whose base date does not parse keeps HasBase=false, which
// makes the C# state body report "no base expiry".
func ImportCollectBoxCatalog(a *pvf.Archive) (*CollectBoxCatalog, error) {
	if a == nil {
		return nil, fmt.Errorf("collect box catalog requires a script source")
	}
	tokens, err := a.Tokens(collectBoxPath)
	if err != nil {
		return nil, err
	}
	blocks, err := textBlocks(tokens, "collect box info")
	if err != nil {
		return nil, err
	}
	out := &CollectBoxCatalog{byIdx: map[int]int{}}
	for _, block := range blocks {
		sections := textSections(block)
		box := CollectBoxInfo{Index: -1}
		for _, section := range sections {
			switch section.name {
			case "index":
				if len(section.values) != 1 || section.values[0].Type != 0 {
					return nil, fmt.Errorf("collect box: invalid or conflicting [index]")
				}
				box.Index = int(section.values[0].Value)
			case "visible item list":
				for _, t := range section.values {
					if t.Type != 0 {
						return nil, fmt.Errorf("collect box: invalid integers [visible item list]")
					}
					if t.Value > 0 {
						box.Items = append(box.Items, uint32(t.Value))
					}
				}
			case "base expiration date":
				if len(section.values) != 1 || section.values[0].Text == "" {
					return nil, fmt.Errorf("collect box: invalid text [base expiration date]")
				}
				if at, ok := parseCollectBoxDate(section.values[0].Text); ok {
					box.BaseExpiry, box.HasBase = at, true
				}
			}
		}
		if box.Index < 0 {
			return nil, fmt.Errorf("collect box: missing [index]")
		}
		out.byIdx[box.Index] = len(out.Boxes)
		out.Boxes = append(out.Boxes, box)
	}
	if len(out.Boxes) == 0 {
		return nil, fmt.Errorf("collect box: no [collect box info] block")
	}
	sort.Slice(out.Boxes, func(i, j int) bool { return out.Boxes[i].Index < out.Boxes[j].Index })
	out.byIdx = make(map[int]int, len(out.Boxes))
	for i, box := range out.Boxes {
		out.byIdx[box.Index] = i
	}
	return out, nil
}

// parseCollectBoxDate mirrors DateTimeOffset.TryParse(..., InvariantCulture,
// AssumeLocal): the PVF text has no zone, so it is read as local time.
func parseCollectBoxDate(text string) (time.Time, bool) {
	text = strings.TrimSpace(text)
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	} {
		if at, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return at, true
		}
	}
	return time.Time{}, false
}
