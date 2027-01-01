package main

import (
	"context"
	"fmt"

	"dnflocal/internal/catalog"
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(2396, paradoxEntry) }

func paradoxEntry(env compatOpEnv) error {
	if !paradoxGuard(env, 2396, []int{29}) {
		return nil
	}
	st, role, err := paradoxState(env)
	if err != nil {
		return env.send(1, 2396, []byte{0, 22, 0})
	}
	req, perr := gamewire.ParseParadoxEntry(env.plain)
	if perr != nil || req.Row < 0 || req.Row >= catalog.ParadoxAreas || req.Column < 0 || req.Column >= catalog.ParadoxCells || req.Region != st.Region {
		return env.send(1, 2396, []byte{0, 22, 0})
	}
	area, cell := req.Row, req.Column
	bit := int64(1) << uint(area*catalog.ParadoxCells+cell)
	def, ok := catalog.ParadoxCellAt(st.Region, st.Preset, area, cell)
	if !ok {
		return env.send(1, 2396, []byte{0, 22, 0})
	}
	fail := func(notice string) error {
		paradoxNotice(env, notice)
		return env.send(1, 2396, []byte{0, 22, 0})
	}
	if st.Cleared&bit != 0 {
		return fail(fmt.Sprintf("迷宫%d区%d格已通关。", area+1, cell))
	}
	if def.Type == "MAIN" {
		if !catalog.ParadoxCanEnterCenter(area, st.Cleared) {
			return fail(fmt.Sprintf("需先通关前置区域的中心节点。"))
		}
	} else if st.Visible&bit == 0 {
		return fail("该节点尚未揭示。")
	}
	notice := fmt.Sprintf("已通关迷宫%d区%d格 %s/%s。", area+1, cell, def.Type, def.Detail)
	// 节点奖励:额外券节点直接补给账号券;其余节点仅记录通关。
	if def.Type == "BONUS" {
		switch def.Detail {
		case "BONUS_DISCOVERY_TICKET":
			st.DiscoveryTickets++
			notice = fmt.Sprintf("获得调查券 ×1,当前 %d 张。", st.DiscoveryTickets)
		case "BONUS_INVESTIGATION_SIDE_TICKET":
			st.SideTickets++
			notice = fmt.Sprintf("获得支线券 ×1,当前 %d 张。", st.SideTickets)
		}
	}
	st.Visible |= bit
	st.Cleared |= bit
	if err := env.store.ParadoxSave(context.Background(), role, st); err != nil {
		return fail("悖论迷宫数据暂不可用。")
	}
	env.log("paradox_entry", map[string]any{"area": area, "cell": cell, "type": def.Type, "detail": def.Detail, "cleared": st.Cleared})
	body := []byte{1, 0, 0, 0, 0, byte(req.Row), byte(req.Column), req.Relics[0], req.Relics[1], req.Relics[2]}
	if err := env.send(1, 2396, body); err != nil {
		return err
	}
	if err := paradoxSendProjection(env, st, 0, nil); err != nil {
		return err
	}
	paradoxNotice(env, notice)
	return nil
}
