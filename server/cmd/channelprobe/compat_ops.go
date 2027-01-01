package main

import (
	"context"
	"encoding/json"
	"fmt"

	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

// compatOpEnv carries the per-frame context the CN 115 compatibility handlers
// need. They mirror the C# handlers listed in 修复/C#-Go协议玩法缺口清单.md.
type compatOpEnv struct {
	store *characters.Store
	role  *characters.Role
	send  func(kind byte, id uint16, payload []byte) error
	event func(map[string]any)
	plain []byte
	// raw is the full client frame (13-byte header + encrypted body). Handlers
	// that mirror a C# frame.Length check need it.
	raw       []byte
	op        uint16
	seq       uint16
	cube      *catalog.CubeContractCatalog
	favor     *catalog.NpcFavorCatalog
	awakening *catalog.EquipmentAwakeningCatalog
	gear      *catalog.PVFEquipmentLookup
	// inTown reports whether the connection is in an ordinary town with no
	// dungeon, adventure or tutorial session active. Handlers that mirror a C#
	// "requires town" guard need it.
	inTown func() bool
	// cats carries the PVF catalogs the cn115_ops2 handlers read.
	cats cn115Catalogs
	// itemInfo resolves an item template to its stackable definition. The dnl
	// handlers (1914 委托礼盒 / 1916 每日任务礼袋 / 1913 赠礼)用它在普通背包落位。
	itemInfo func(template uint32) (kind string, stackable bool, stackLimit uint32, ok bool)
	// CN 56.7.15 avatar/emblem/inheritance catalogs loaded at startup.
	tickets      *catalog.UpgradeTicketCatalog
	emblemCat    *catalog.Emblem567Catalog
	avatarDisj   *catalog.AvatarDisjoint567Catalog
	avatarRecast *catalog.AvatarRecast567Catalog
	inheritCat   *catalog.EquipmentInheritance567Catalog
	resonanceCat *catalog.SymbolResonance567Catalog
	// refreshActorDetail republishes the actor profile after inventory changes.
	refreshActorDetail func(reason string, items []characters.Item, role int64, force bool) bool
	// mailAlarm re-notifies pending mail after a failure reward is queued.
	mailAlarm func() bool
}

// town mirrors the C# town guard. A nil gate is treated as "in town" so unit
// tests and non-session callers keep working.
func (e compatOpEnv) town() bool {
	if e.inTown == nil {
		return true
	}
	return e.inTown()
}

// account returns the account that owns the selected character.
func (e compatOpEnv) account() string {
	if e.store == nil || e.role == nil {
		return ""
	}
	account, err := e.store.AccountOf(context.Background(), e.role.ID)
	if err != nil {
		return ""
	}
	return account
}

// machineLevel and machineEndurance read the saved disassembler machine so the
// N205 expert state can be re-projected after a committed maintenance.
func (e compatOpEnv) machineLevel() uint32 {
	state, err := e.machine()
	if err != nil {
		return 0
	}
	return state.MachineLevel
}

func (e compatOpEnv) machineEndurance() uint32 {
	state, err := e.machine()
	if err != nil {
		return 0
	}
	return state.Endurance
}

func (e compatOpEnv) machine() (characters.ExpertMachineState, error) {
	if e.store == nil || e.role == nil {
		return characters.ExpertMachineState{}, fmt.Errorf("no store")
	}
	return e.store.ExpertMachine(context.Background(), e.role.ID)
}

// replayKey mirrors Cn110EconomicWireReplayR130.Resolve. An unavailable replay
// store yields "", which the caller must treat as a refused request, exactly as
// the C# InvalidOperationException does.
func (e compatOpEnv) replayKey(family string, request []byte) string {
	if e.store == nil || e.role == nil {
		return ""
	}
	account := e.account()
	if account == "" {
		return ""
	}
	key, err := e.store.EconomicReplayKey(context.Background(), account, e.role.ID, family, e.seq, request)
	if err != nil {
		return ""
	}
	return key
}

func (e compatOpEnv) log(kind string, extra map[string]any) {
	if e.event == nil {
		return
	}
	m := map[string]any{"kind": kind, "command": e.op, "request_hex": fmt.Sprintf("%x", e.plain)}
	if e.role != nil {
		m["role"] = e.role.ID
	}
	for k, v := range extra {
		m[k] = v
	}
	e.event(m)
}

func (e compatOpEnv) roleID() int64 {
	if e.role == nil {
		return 0
	}
	return e.role.ID
}

func (e compatOpEnv) save(key string, v any) error {
	if e.store == nil {
		return fmt.Errorf("no store")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return e.store.CompatWrite(context.Background(), e.roleID(), key, b)
}

func (e compatOpEnv) load(key string, out any) bool {
	if e.store == nil {
		return false
	}
	b, ok, err := e.store.CompatRead(context.Background(), e.roleID(), key)
	if err != nil || !ok || len(b) == 0 {
		return false
	}
	if out != nil {
		if json.Unmarshal(b, out) != nil {
			return false
		}
	}
	return true
}

// compatOpsDispatch returns handled=true for every opcode owned by the compat
// layer. Callers must continue the frame loop after a handled opcode.

// compatRestoreSnapshots pushes the persisted compatibility state right after a
// character is selected so the client shows saved values without an explicit
// request (mirrors the C# login restores for favor/wish/cube/collect-box).
func compatRestoreSnapshots(store *characters.Store, role characters.Role, send func(byte, uint16, []byte) error, event func(map[string]any), cats cn115Catalogs) error {
	env := compatOpEnv{store: store, role: &role, send: send, event: event, cats: cats}
	// NPC favor (733): entries stored as map[npc]favorState.
	favors := map[uint32]*compatFavorState{}
	if env.load("npc.favor", &favors) && len(favors) > 0 {
		entries := make([]gamewire.NpcFavorEntry, 0, len(favors))
		for _, st := range favors {
			colors := make([]gamewire.NpcFavorColor, 0, 4)
			for i := 0; i < 4; i++ {
				if st.Colors[i] != 0 {
					colors = append(colors, gamewire.NpcFavorColor{Slot: byte(i), Value: st.Colors[i]})
				}
			}
			entries = append(entries, gamewire.NpcFavorEntry{Npc: st.Npc, Point: st.Point, Colors: colors})
		}
		if err := send(0, 733, gamewire.NpcFavorSnapshot(entries)); err != nil {
			return err
		}
	}
	// Epic wish list (1280).
	wish := compatWishState{}
	if env.load("wish.items", &wish) {
		if err := send(0, 1280, gamewire.WishItemsSnapshot(wish.First, wish.Second)); err != nil {
			return err
		}
	}
	// 心情列表 CN1545 第 5 页(账号已解锁心情):选角恢复阶段先发一次,
	// 城镇初始化收尾后再随 345 称号同步补发(见 main.go sendMoodAndTitleSync)。
	if err := sendMoodPage5(env); err != nil {
		return err
	}
	// Collect box: mirror Cn115CollectBoxHandler.RestoreAsync when the PVF box
	// catalog is loaded, otherwise fall back to "no selected box".
	if cats.collectBox != nil {
		return cn115CollectBoxRestore(env, cats)
	}
	none := make([]byte, 8)
	none[1] = 1
	if err := send(0, 1018, none); err != nil {
		return err
	}
	return nil
}

// sendCubeContractSnapshot mirrors C# Cn115Premiums.SendAsync -> CubeContract.
// SendSnapshotAsync: the persisted 889 selection follows the N66 premium
// duration packets. Sending 889 during character selection before N66 left
// the contract inactive after every relogin. Like C# Current(), the selection
// is only reported while premium type 97 is still active.
func sendCubeContractSnapshot(store *characters.Store, roleID int64, send func(byte, uint16, []byte) error) (byte, error) {
	selection := byte(0xff)
	active := false
	rows, err := store.ShopContracts(context.Background(), roleID)
	if err != nil {
		return selection, err
	}
	for _, c := range rows {
		if c.Type == catalog.ContractCube {
			active = true
			env := compatOpEnv{store: store, role: &characters.Role{ID: roleID}}
			state := compatCubeState{Selection: 0xff}
			env.load("cube.contract", &state)
			if raw, ok, readErr := store.CompatRead(context.Background(), roleID, "cube.contract"); readErr == nil && ok && len(raw) == 1 {
				state.Selection = raw[0]
			}
			if state.Selection != 0xff {
				selection = state.Selection
			}
			break
		}
	}
	if !active {
		selection = 0xff
	}
	return selection, send(0, 889, gamewire.CubeContractSnapshot(0, selection))
}

// compatOpsDispatch 保留给旧调用点/测试:所有原 compat 协议已迁到
// cn115_opNNN.go 的注册表,由 cn115OpsDispatch/cn115ProtoDispatch 统一分发。
func compatOpsDispatch(env compatOpEnv) (bool, error) {
	return cn115ProtoDispatch(env)
}
