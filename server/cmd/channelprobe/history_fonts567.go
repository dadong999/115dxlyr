package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"sync"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

type historyFonts567 struct {
	items   map[uint32]catalog.HistoryFont567
	skins   map[uint32]bool
	tickets *catalog.UpgradeTicketCatalog
	mu      sync.Mutex
}

func loadHistoryFonts567(products map[uint32]catalog.HistoryProduct567, tickets *catalog.UpgradeTicketCatalog) (historyFonts567, error) {
	items, err := tickets.HistoryFonts567(products)
	if err != nil {
		return historyFonts567{}, err
	}
	skins := map[uint32]bool{catalog.NormalFont567: true, catalog.CumulativeFont567: true}
	for _, def := range items {
		skins[def.SkinID] = true
	}
	return historyFonts567{items: items, skins: skins, tickets: tickets}, nil
}

func selectedFont567(category byte, skin uint32) entryPacket {
	b := make([]byte, 16)
	b[0] = category
	binary.LittleEndian.PutUint32(b[1:], skin)
	return entryPacket{"history_font_selected", 0, 1546, b}
}

// Damage fonts share page 2, but normal and cumulative damage have their
// own selections. Sources are character-bound, so the account list is empty.
func (f historyFonts567) packets(state characters.FontState567) []entryPacket {
	ids := []uint32{catalog.NormalFont567, catalog.CumulativeFont567}
	for _, id := range state.Owned {
		if id != 0 && id != catalog.NormalFont567 && id != catalog.CumulativeFont567 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 2 {
		return nil
	}
	slices.Sort(ids)
	if !slices.Contains(ids, state.Normal) {
		state.Normal = catalog.NormalFont567
	}
	if !slices.Contains(ids, state.Cumulative) {
		state.Cumulative = catalog.CumulativeFont567
	}
	// Page, two list lengths and 8-byte permanent rows, then the five
	// zero trailer bytes and alignment used by the skin storage messages.
	b := make([]byte, (5+8*len(ids)+5+7)&^7)
	b[0] = 2
	binary.LittleEndian.PutUint16(b[1:], uint16(len(ids)))
	for i, id := range ids {
		binary.LittleEndian.PutUint32(b[3+i*8:], id)
	}
	return []entryPacket{
		{"history_fonts_owned", 0, 1545, b},
		selectedFont567(2, state.Normal),
		selectedFont567(6, state.Cumulative),
	}
}

func (f historyFonts567) snapshot(store *characters.Store, role int64) ([]entryPacket, error) {
	if len(f.items) == 0 {
		return nil, nil
	}
	state, err := store.HistoryFonts567(context.Background(), role)
	if err != nil {
		return nil, err
	}
	return f.packets(state), nil
}

func (f *historyFonts567) handle(store *characters.Store, role characters.Role, op uint16, p []byte, inTown, raid bool) ([]entryPacket, bool, error) {
	if len(f.items) == 0 {
		return nil, false, nil
	}
	ctx := context.Background()
	le := binary.LittleEndian
	fail := func(err error) ([]entryPacket, bool, error) {
		body := characters.Refusal()
		if op == 507 {
			body = shopMedicineRefusal507(p)
		}
		return []entryPacket{{"history_font_rejected", 1, op, body}}, true, err
	}
	switch op {
	case 507:
		if len(p) < 11 {
			return nil, false, nil
		}
		action := le.Uint32(p[7:])
		if action != 198 && action != 169 && action != 199 {
			return nil, false, nil
		}
		// The wire action names the operation only. The store resolves
		// the actual item and its skin from the character's current slot.
		var want [80]byte
		copy(want[:2], p[:2])
		le.PutUint32(want[7:], action)
		want[63] = 1
		if !inTown || !bytes.Equal(p, want[:]) {
			return fail(fmt.Errorf("invalid damage font registration"))
		}
		slot := le.Uint16(p)
		template, terr := store.StackableTemplateAt(ctx, role.ID, slot)
		if terr != nil {
			return fail(terr)
		}
		def, resolved := f.resolve(template)
		if !resolved {
			return fail(fmt.Errorf("unavailable damage font item"))
		}
		state, item, fresh, err := store.RegisterFont567(ctx, role.ID, slot, map[uint32]catalog.HistoryFont567{template: def}, raid)
		if err != nil {
			return fail(err)
		}
		ack := make([]byte, 16)
		ack[0] = 1
		copy(ack[1:4], p[:3])
		le.PutUint32(ack[4:], action)
		if fresh {
			ack[8] = 1
		}
		out := []entryPacket{{"history_font_registered", 1, 507, ack}}
		out = append(out, f.packets(state)...)
		row := gamewire.EmptyItemRecord(item.Slot)
		if item.Quantity != 0 {
			row = gamewire.StoredItemRecord(item)
		}
		out = append(out, entryPacket{"history_font_inventory", 0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)})
		return out, true, nil
	case 1565:
		if len(p) < 4 {
			return nil, false, nil
		}
		category := le.Uint32(p)
		if category != 2 && category != 6 {
			return nil, false, nil
		}
		var unused [19 * 4]byte
		skin := le.Uint32(p[8:])
		state, serr := store.HistoryFonts567(ctx, role.ID)
		if serr != nil {
			return fail(serr)
		}
		known := f.skins[skin] || slices.Contains(state.Owned, skin)
		if len(p) != 88 || le.Uint32(p[4:]) != 0 || !bytes.Equal(p[12:], unused[:]) || !known {
			return fail(fmt.Errorf("invalid damage font selection"))
		}
		if err := store.SelectFont567(ctx, role.ID, category, skin); err != nil {
			return fail(err)
		}
		ack := make([]byte, 96)
		ack[0] = 1
		copy(ack[1:], p)
		return []entryPacket{selectedFont567(byte(category), skin), {"history_font_applied", 1, 1565, ack}}, true, nil
	}
	return nil, false, nil
}

// resolve accepts newer damage font consumables (for example 490044737 with
// skin 400000099) that are not part of the historical shop list. The script
// carries [action type] [add skin storage] <skin> and a DamageFont icon.
func (f *historyFonts567) resolve(template uint32) (catalog.HistoryFont567, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if def, ok := f.items[template]; ok {
		return def, true
	}
	if f.tickets == nil {
		return catalog.HistoryFont567{}, false
	}
	it, ok := f.tickets.StackableDef(template)
	if !ok || !it.Stackable || it.Kind != "[waste]" || it.MinimumLevel > 1 {
		return catalog.HistoryFont567{}, false
	}
	cells := it.Source.Cells
	skin := uint32(0)
	targetOK := false
	fontIcon := false
	def := catalog.HistoryFont567{}
	for i, c := range cells {
		if c.Type != 3 {
			continue
		}
		switch c.Text {
		case "[action type]":
			j := i + 1
			if j+2 < len(cells) && cells[j].Type == 6 && cells[j].Text == "[add skin storage]" && cells[j+1].Type == 0 && cells[j+1].Value > 0 {
				skin = uint32(cells[j+1].Value)
			}
		case "[action target]":
			if i+1 < len(cells) && cells[i+1].Type == 6 && (cells[i+1].Text == "[character]" || cells[i+1].Text == "[account]") {
				targetOK = true
			}
		case "[icon]":
			if i+1 < len(cells) && cells[i+1].Type == 6 && strings.Contains(strings.ToLower(cells[i+1].Text), "damagefont") {
				fontIcon = true
			}
		case "[action usable place]":
			for j := i + 1; j < len(cells) && cells[j].Type != 3; j++ {
				if cells[j].Type == 6 && cells[j].Text == "[dont use assult]" {
					def.ExcludeRaid = true
				}
			}
		}
	}
	if skin == 0 || !targetOK || !fontIcon {
		return catalog.HistoryFont567{}, false
	}
	def.SkinID = skin
	f.items[template] = def
	f.skins[skin] = true
	return def, true
}
