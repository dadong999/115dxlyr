// Package tutorial owns the source-defined first dungeon session.
package tutorial

import (
	"context"
	"crypto/rand"
	"dnflocal/internal/catalog"
	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"encoding/binary"
	"fmt"
	"time"
)

type Packet struct {
	Name string
	Kind byte
	ID   uint16
	Body []byte
}
type Session struct {
	Arbitrator             *catalog.Arbitrator567
	ArbEntry               *characters.ArbitratorEntry567
	QuestPreviewExperience uint32
	QuestExperiencePreview func(uint16) (uint32, error)
	GuildProgressRules     *catalog.GuildProgressRules
	ExplorerRules          *catalog.ExplorerCatalog
	CardTemplate           uint32
	CardGold               uint32
	CardClaimed            bool
	StartedAt              time.Time
	ResultPackets          []Packet
	CardPhase              byte
	Route                  catalog.Tutorial
	Dungeon                catalog.Dungeon
	Actor                  uint16
	FatigueLimit           uint16
	FatigueUsed            uint16
	EntryCosts             []characters.DungeonEntryCost
	Order                  *catalog.OrderLootRoll
	NightmareRecovery      *characters.NightmareRecoveryUse
	PrimevalRoad           *catalog.PrimevalRoad
	originBranch           uint32 // visited origin map, retained after returning to the crack
	OrderMail              bool
	orderName              []byte
	orderItems             []characters.MailAttachment
	orderOmen              *catalog.OrderOmenDecision
	Gate                   bool
	Active                 bool
	Graduated              bool
	Normal                 bool
	Training               bool
	// Scripted scenes acknowledge actor removal without battle settlement.
	CinematicOnly      bool
	EpilogueMovies567  map[uint32]bool
	EpilogueSettled567 bool
	// Raid scenes share map loading and death acknowledgements, but the
	// raid session owns progress. Never start ordinary reward settlement.
	Raid            bool
	RaidRoomCleared bool
	// A scripted course can restrict exits and allow directed links between
	// non-adjacent rooms. The destination must still exist in this maze.
	RaidExitAllowed                 func(from, to [2]byte, adjacent bool) bool
	Completed                       bool
	destiny3LifeEnabled             bool
	destiny3Lives, destiny3LifeUsed uint32
	BossTarget                      uint16
	BossCheckRequested              bool
	RoomDead                        map[uint32]map[uint16]bool
	Loaded                          bool
	Room                            catalog.Room
	Dead                            map[uint16]bool
	// Life is separate from the per-room monster death records above.
	life                playerLife
	legion              *legionLife
	raidRevive          *RaidReviveBudget
	Odyssey             bool
	OdysseyDrops        *catalog.OdysseyDrops
	odysseyMaze         *catalog.OdysseyMaze
	odysseyMovePending  *odysseyMoveRequest
	odysseyClearPending []Packet
	Store               *characters.Store
	Role                int64
	Gameplay            *catalog.Gameplay
	RandomOptions       *catalog.RandomOptionCatalog
	dropRandom          catalog.OrdinaryRandom
	Run                 string
	Drops               map[uint32]Drop
	NextDrop            uint32
	NextSceneSlot       uint32
	OnClear             func(uint32) error
	LastDiscardRequest  string
	LastDiscardPackets  []Packet
}

func NewQuestDungeon(d catalog.Dungeon, actor uint16) (*Session, error) {
	for _, r := range d.Rooms {
		if [2]byte{r.X, r.Y} == d.Start {
			return &Session{Route: catalog.Tutorial{Dungeon: d.ID}, Dungeon: d, Actor: actor, Room: r, Normal: true, Gate: true}, nil
		}
	}
	return nil, fmt.Errorf("quest dungeon start room absent")
}

func New(c catalog.Starter, d catalog.Dungeons, job byte, actor uint16) (*Session, error) {
	p, e := c.Profession(job)
	if e != nil {
		return nil, e
	}
	route, e := c.TutorialFor(p.Job, 0)
	if e != nil {
		return nil, e
	}
	def, e := d.Find(route.Dungeon)
	if e != nil {
		return nil, e
	}
	for _, r := range def.Rooms {
		if [2]byte{r.X, r.Y} == def.Start {
			return &Session{Route: route, Dungeon: def, Actor: actor, Room: r}, nil
		}
	}
	return nil, fmt.Errorf("source tutorial start room absent")
}
func (s *Session) Handle(id uint16, b []byte) ([]Packet, error) {
	if s.Arbitrator != nil && id != 37 {
		if id == 16 {
			return s.StartArbitrator567(b)
		}
		return s.arb567(id, b)
	}
	if s.Training {
		switch id {
		case 15, 16, 45:
			return s.trainingHandle(id, b)
		case 37: // Use current ordinary loading response.
		default:
			return nil, fmt.Errorf("training command cannot settle or mutate inventory")
		}
	}
	if s.Dungeon.TrainingRoom {
		switch id {
		case 39, 46, 69, 70, 71, 72:
			// Training dummies are client-managed. Never turn a dummy kill
			// into a battle reward, quest objective or clear result.
			return nil, nil
		case 43:
			return []Packet{PickupRefusal(21)}, nil
		}
	}
	if s.PlayerDead() {
		switch id {
		case 43:
			return []Packet{{"dead_pickup_refused", 1, 43, []byte{0, 21, 0, 0, 0, 0, 0, 0}}}, nil
		case 45:
			return nil, nil
		}
	}
	if s.Graduated && (id == 15 || id == 16) {
		return nil, fmt.Errorf("tutorial already completed for this role")
	}
	switch id {
	case 15:
		if len(b) != 8 || binary.LittleEndian.Uint32(b) != s.Route.Dungeon || binary.LittleEndian.Uint32(b[4:]) != 0 {
			return nil, fmt.Errorf("not this character's tutorial gate")
		}
		s.Gate = true
		// Current CN 14575a640 consumes 45 bytes for the empty solo
		// preparation shape (the older DFO fixture consumes 36).
		preparation := make([]byte, 45)
		if s.Dungeon.TrainingRoom {
			preparation[3], preparation[21], preparation[27], preparation[42] = 1, 1, 1, 1
		}
		return []Packet{{"tutorial_gate_ack", 1, 15, []byte{1}}, {"tutorial_preparation", 0, 27, preparation}}, nil
	case 16:
		if !s.Gate || s.Active || len(b) != 32 || binary.LittleEndian.Uint32(b) != s.Route.Dungeon {
			return nil, fmt.Errorf("invalid tutorial selection")
		}
		//1470e66ea writes the accepted quest u32 at byte16 for a story
		// selection. Auto tutorial selection instead has zero there.
		if s.Normal && binary.LittleEndian.Uint32(b[16:]) != uint32(s.Dungeon.QuestID) {
			return nil, fmt.Errorf("selected quest does not match source maze")
		}
		// Odyssey's client may omit the default or send the authored tier.
		if s.Odyssey {
			if err := s.prepareOdyssey(); err != nil {
				return nil, err
			}
		}
		for i, v := range b[4:] {
			at := i + 4
			if at == 8 && s.Dungeon.TrainingRoom {
				if v != 1 {
					return nil, fmt.Errorf("missing training room flag")
				}
				continue
			}
			if s.Odyssey && at == 4 && v == s.odysseyMaze.Difficulty {
				continue
			}
			if at == 4 && s.Normal && !s.Odyssey && (s.Dungeon.SeonNormal() || s.Dungeon.SeaRoute567()) {
				if v > 4 || v != s.Dungeon.Difficulty {
					return nil, fmt.Errorf("Seon difficulty differs from admission")
				}
				continue
			}
			if s.Normal && at >= 16 && at < 20 {
				continue
			}
			if at == 9 || at == 10 {
				if v != 255 {
					return nil, fmt.Errorf("tutorial party is unsupported")
				}
			} else if v != 0 {
				return nil, fmt.Errorf("unsupported dungeon selection option at %d", at)
			}
		}
		started, e := s.Start()
		if e != nil {
			return nil, e
		}
		return append([]Packet{{"tutorial_select_ack", 1, 16, []byte{1}}}, started...), nil
	case 37:
		if !s.Active || len(b) != 16 {
			return nil, fmt.Errorf("unexpected dungeon loading record")
		}
		for _, v := range b {
			if v != 0 {
				return nil, fmt.Errorf("unknown dungeon loading option")
			}
		}
		if s.Store != nil && !s.Normal {
			if e := s.Store.SaveTutorialRoom(context.Background(), s.Role, s.Gameplay.Source.Checksum, s.Room.ID); e != nil {
				return nil, e
			}
		}
		if s.Raid && s.Room.DynamicBoss != 0 {
			// Duplicate C37 is a loading retry. Never create a second copy
			// or bring slain actors back when replaying the acknowledgement.
			out := []Packet{{"legion_loading_ack", 1, 37, []byte{1}}, {"legion_loaded", 0, 30, make([]byte, 5)}}
			if !s.Loaded {
				body, err := gamewire.LegionDynamicMonsters(s.Room)
				if err != nil {
					return nil, err
				}
				out = append(out, Packet{"legion_dynamic_monsters", 0, 2194, body})
				s.Loaded = true
			}
			return out, nil
		}
		s.Loaded = true
		state := binary.LittleEndian.AppendUint16([]byte{1}, s.Actor)
		state = append(state, 1)
		if s.Order != nil && s.PrimevalRoad == nil {
			first := s.orderStateID()
			packets := []Packet{
				{"order_loading_ack", 1, 37, []byte{1}},
				{"order_actor_state", 0, 3, state},
			}
			if first != 0 {
				packets = append(packets,
					Packet{"order_state", 0, first, s.orderAbyssState(s.Completed)},
					Packet{"order_counter", 0, first + 1, s.orderAbyssCounter()},
					Packet{"order_grade", 0, first + 2, gamewire.OrderAbyssGrade(s.Order.PrimerGrade, s.Order.OathGrade)},
				)
			}
			return append(packets, Packet{"order_loaded", 0, 30, make([]byte, 5)}), nil
		}
		return []Packet{{"tutorial_loading_ack", 1, 37, []byte{1}}, {"tutorial_actor_state", 0, 3, state}, {"tutorial_loaded", 0, 30, make([]byte, 5)}}, nil
	case 191:
		// The current PVF story maps use request type 3 for the resume edge
		// (observed on 100008694).  It is a valid source state, not malformed
		// padding; rejecting it leaves the client on a black cinematic screen.
		if !s.Active || len(b) != 16 || b[0] > 1 || b[1] > 3 {
			return nil, fmt.Errorf("invalid story pause request")
		}
		for _, v := range b[2:] {
			if v != 0 {
				return nil, fmt.Errorf("unknown story pause tail")
			}
		}
		body := binary.LittleEndian.AppendUint16(nil, s.Actor)
		body = append(body, b[0], b[1])
		packets := []Packet{{"tutorial_story_pause", 0, 170, body}}
		// Current layered story maps use state=1/type=3 as the resume edge.
		// The EXE accepts CMD170 but keeps the scene controller paused until the
		// matching 4-byte actor-state notification arrives.  Without it the
		// screen stays black and no further room request is emitted.
		if b[1] == 3 {
			state := binary.LittleEndian.AppendUint16([]byte{1}, s.Actor)
			state = append(state, 1)
			packets = append(packets, Packet{"tutorial_story_resume_state", 0, 3, state})
		}
		return packets, nil
	case 39:
		if !s.Active || !s.Loaded || len(b) < 64 || len(b) > 4096 {
			return nil, fmt.Errorf("invalid tutorial scene death record")
		}
		entity := binary.LittleEndian.Uint32(b)
		if s.Order != nil || s.Raid || s.Odyssey {
			// The CN solo scene key is a u16. The next field is independent.
			entity = uint32(binary.LittleEndian.Uint16(b))
		}
		if entity >= 12288 && entity-12288 < uint32(len(s.Room.AICharacters)) {
			if s.Dead == nil {
				s.Dead = map[uint16]bool{}
			}
			if s.Dead[uint16(entity)] {
				if s.Odyssey {
					return s.odysseyRetired(uint16(entity), []Packet{{"tutorial_apc_death_ack", 1, 39, []byte{1}}})
				}
				return []Packet{{"tutorial_apc_death_ack", 1, 39, []byte{1}}}, nil
			}
			s.Dead[uint16(entity)] = true
			if s.RoomDead == nil {
				s.RoomDead = map[uint32]map[uint16]bool{}
			}
			s.RoomDead[s.Room.ID] = s.Dead
			body := binary.LittleEndian.AppendUint16(nil, uint16(entity))
			body = append(body, 0, 0, 0, 0, 255, 0, 0)
			packets := []Packet{{"tutorial_apc_death_ack", 1, 39, []byte{1}}, {"tutorial_apc_retired", 0, 38, body}}
			if s.Odyssey {
				return s.odysseyRetired(uint16(entity), packets)
			}
			a := s.Room.AICharacters[entity-12288]
			if !a.Friendly && a.Rank == 3 && [2]byte{s.Room.X, s.Room.Y} == s.Dungeon.Boss {
				s.BossTarget = uint16(entity)
				more, e := s.completeBoss()
				if e != nil {
					return nil, e
				}
				packets = append(packets, more...)
			}
			return packets, nil
		}
		if entity < 4096 || int(entity-4096) >= len(s.Room.Monsters) {
			return nil, fmt.Errorf("death refers to unknown source scene entity")
		}
		if s.Dead == nil {
			s.Dead = map[uint16]bool{}
		}
		if s.Dead[uint16(entity)] {
			if s.Odyssey {
				return s.odysseyRetired(uint16(entity), []Packet{{"tutorial_death_ack", 1, 39, []byte{1}}})
			}
			return []Packet{{"tutorial_death_ack", 1, 39, []byte{1}}}, nil
		}
		body := binary.LittleEndian.AppendUint16(nil, uint16(entity))
		body = append(body, 0, 0, 0, 0, 255, 0, 0)
		// Current CN adds the final u8 at 145710aac; the old DFO eight-byte
		// no-drop shape omits it. Entity + zero drop count precede four flags.
		// This first-playable tutorial path retires source scene entities.
		// Loot/experience and authoritative combat are separate pending rules.
		packets, err := s.DeathPackets(uint16(entity), b, body)
		if err == nil {
			s.Dead[uint16(entity)] = true
			if s.RoomDead == nil {
				s.RoomDead = map[uint32]map[uint16]bool{}
			}
			s.RoomDead[s.Room.ID] = s.Dead
			if s.Odyssey {
				return s.odysseyRetired(uint16(entity), packets)
			}
			if s.Raid {
				target := s.Room.DynamicBoss
				killed := s.Room.Monsters[entity-4096]
				if killed.Rank == 3 && (target == 0 || killed.Template == target) {
					s.RaidRoomCleared = true
					for _, monster := range s.Room.Monsters {
						if monster.Rank == 3 && (target == 0 || monster.Template == target) && !s.Dead[uint16(4096+monster.Row)] {
							s.RaidRoomCleared = false
						}
					}
					if s.RaidRoomCleared && s.legion != nil && s.PlayerDead() {
						// A boss kill can follow C40 in the same combat exchange.
						// Clear the ghost before the next stage, without spending a coin.
						s.life.dead, s.life.returnAt = false, time.Time{}
						packets = append(packets, s.lifeState())
					}
					if s.RaidRoomCleared && s.BossCheckRequested {
						packets = append(packets, Packet{"raid_boss_confirmed", 0, 115, binary.LittleEndian.AppendUint16([]byte{1, 1}, uint16(entity))})
					}
				}
				return packets, nil
			}
			roomClearNotified := false
			if !s.Normal && s.OnClear != nil && len(s.Dead) == len(s.Room.Monsters) {
				if e := s.OnClear(s.Room.ID); e != nil {
					return nil, e
				}
				roomClearNotified = true
			}
			if s.Room.Monsters[entity-4096].Rank == 3 && [2]byte{s.Room.X, s.Room.Y} == s.Dungeon.Boss {
				s.BossTarget = uint16(entity)
			}
			if [2]byte{s.Room.X, s.Room.Y} == s.Dungeon.Boss {
				for _, row := range s.Room.BossFocusRows {
					if entity == 4096+row {
						s.BossTarget = uint16(entity)
					}
				}
			}
			if s.BossTarget != 0 {
				more, e := s.completeBoss()
				if e != nil {
					return nil, e
				}
				packets = append(packets, more...)
			}
			if !s.Completed && !s.Normal && [2]byte{s.Room.X, s.Room.Y} == s.Dungeon.Boss && len(s.Room.ScriptClearRows) > 0 {
				ready := true
				for _, row := range s.Room.ScriptClearRows {
					ready = ready && s.Dead[uint16(4096+row)]
				}
				if ready {
					if s.OnClear != nil && !roomClearNotified {
						if e := s.OnClear(s.Room.ID); e != nil {
							return nil, e
						}
					}
					s.Completed = true
					packets = append(packets, Packet{"source_script_final_complete", 0, 31, make([]byte, 4)})
				}
			}
		}
		return packets, err
	case 117:
		// Venus and Primeval Road send a 56-byte check after the last
		// C39. Do not treat the extended packet as evidence of a kill.
		roadClear := s.PrimevalRoad != nil && s.Dungeon.ID == catalog.PrimevalRoadDungeonID && s.Completed && s.Room.ID == s.Dungeon.ClearMap && s.BossTarget != 0
		// Order dungeons can send the same extended confirmation after a verified C39 clear.
		orderClear := s.Order != nil && s.PrimevalRoad == nil && s.Completed
		extended := len(b) == 56 && (s.Raid && s.RaidRoomCleared || roadClear || s.Odyssey || orderClear)
		if !s.Active || !s.Loaded || (len(b) != 48 && !extended) || binary.LittleEndian.Uint16(b) != s.Actor || s.Room.DynamicBoss == 0 && [2]byte{s.Room.X, s.Room.Y} != s.Dungeon.Boss {
			return nil, fmt.Errorf("invalid boss check")
		}
		target := binary.LittleEndian.Uint16(b[2:])
		if s.Odyssey && !s.odysseyTarget(target) {
			return nil, fmt.Errorf("boss check outside odyssey objective")
		}
		if extended && !s.Dead[target] {
			return nil, fmt.Errorf("unconfirmed boss target")
		}
		found := false
		hasRankedBoss := false
		for _, m := range s.Room.Monsters {
			hasRankedBoss = hasRankedBoss || m.Rank == 3
		}
		for _, a := range s.Room.AICharacters {
			if a.Rank == 3 {
				hasRankedBoss = true
			}
		}
		for _, m := range s.Room.Monsters {
			focus := len(s.Room.BossFocusRows) == 0
			for _, row := range s.Room.BossFocusRows {
				focus = focus || row == m.Row
			}
			if uint16(4096+m.Row) == target && (s.Room.DynamicBoss == 0 || s.Room.DynamicBoss == m.Template) && (m.Rank == 3 || !hasRankedBoss && m.Team != 0 && focus) {
				found = true
			}
		}
		for _, a := range s.Room.AICharacters {
			if uint16(12288+a.Row) == target && a.Rank == 3 && !a.Friendly {
				found = true
			}
		}
		if !found || s.BossTarget != 0 && s.BossTarget != target {
			return nil, fmt.Errorf("boss target mismatch")
		}
		s.BossTarget = target
		s.BossCheckRequested = true
		if s.Completed || s.RaidRoomCleared {
			return []Packet{{"boss_check_replayed", 0, 115, binary.LittleEndian.AppendUint16([]byte{1, 1}, target)}}, nil
		}
		return s.completeBoss()
	case 43:
		return s.Pickup(b)
	case 46, 69, 70, 71, 72:
		return s.Settlement(id, b)
	case 47:
		return s.DiscardGold(b)
	case 393:
		return s.UnsealRandomOption(b)
	case 143:
		return s.TutorialFlag(b)
	case 44:
		return s.UseStackable(b)
	case 19:
		return s.MoveEquipment(b)
	case 45:
		if s.Dungeon.TrainingRoom {
			if !s.Active || !s.Loaded || len(b) != 128 || b[10] != 0 || b[1] != 0 || b[0] == s.Room.X {
				return nil, fmt.Errorf("invalid training room warp")
			}
			return s.moveRoom(b[0], b[1], false)
		}
		if s.Odyssey && s.Active && s.Loaded && len(b) == 128 {
			return s.odysseyMove(*(*[128]byte)(b))
		}
		if s.PrimevalRoad == nil && len(b) == 128 && b[0] == s.Room.X && b[1] == s.Room.Y {
			return s.changeLayer(b)
		}
		// Current CN airship transition capture is 128 decrypted bytes,
		// unlike the DFO reference's 160. Only the verified target XY is
		// projected here; retained actor/check/transition fields stay opaque.
		if !s.Active || !s.Loaded || len(b) != 128 {
			return nil, fmt.Errorf("unexpected tutorial room transition")
		}
		return s.moveRoom(b[0], b[1], true)
	}
	return nil, fmt.Errorf("tutorial command not implemented")
}

// WarpRaidRoom is a scripted door transition. Keep the same room and exit
// checks as a normal move, without acknowledging an unsolicited C45.
func (s *Session) WarpRaidRoom(to [2]byte) ([]Packet, error) {
	if !s.Active || !s.Loaded || !s.Raid || s.RaidExitAllowed == nil {
		return nil, fmt.Errorf("raid warp unavailable")
	}
	return s.moveRoom(to[0], to[1], false)
}

func (s *Session) moveRoom(x, y byte, ack bool) ([]Packet, error) {
	distance := func(a, b byte) int {
		n := int(a) - int(b)
		if n < 0 {
			return -n
		}
		return n
	}
	adjacent := distance(x, s.Room.X)+distance(y, s.Room.Y) == 1
	if s.PrimevalRoad != nil {
		if !s.canMovePrimevalRoad([2]byte{x, y}) {
			return nil, fmt.Errorf("closed primeval road exit")
		}
	} else if s.Dungeon.SeaRoute567() {
		if !s.Dungeon.SeaAllowsMove567([2]byte{s.Room.X, s.Room.Y}, [2]byte{x, y}) {
			return nil, fmt.Errorf("closed sea route exit")
		}
	} else if s.Odyssey {
		if !s.odysseyExit([2]byte{x, y}) {
			return nil, fmt.Errorf("closed odyssey exit")
		}
	} else if s.Raid && s.RaidExitAllowed != nil {
		if !s.RaidExitAllowed([2]byte{s.Room.X, s.Room.Y}, [2]byte{x, y}, adjacent) {
			return nil, fmt.Errorf("closed course exit")
		}
	} else if s.Training {
		if x == s.Room.X && y == s.Room.Y {
			return nil, fmt.Errorf("training move to current room")
		}
	} else if !adjacent && !s.Dungeon.TrainingRoom {
		return nil, fmt.Errorf("non-adjacent tutorial transition")
	}
	for _, room := range s.Dungeon.Rooms {
		if room.X != x || room.Y != y {
			continue
		}
		var seed uint32
		if e := binary.Read(rand.Reader, binary.LittleEndian, &seed); e != nil {
			return nil, e
		}
		snapshot := room
		snapshot.Monsters = nil
		snapshot.AICharacters = nil
		for _, m := range room.Monsters {
			if !s.RoomDead[room.ID][uint16(4096+m.Row)] {
				snapshot.Monsters = append(snapshot.Monsters, m)
			}
		}
		for _, a := range room.AICharacters {
			if !s.RoomDead[room.ID][uint16(12288+a.Row)] {
				snapshot.AICharacters = append(snapshot.AICharacters, a)
			}
		}
		body, e := gamewire.StartMapState(snapshot, seed, 0, 1)
		if e != nil {
			return nil, e
		}
		fatigue, e := s.spendRoomFatigue(room)
		if e != nil {
			return nil, e
		}
		s.Room = room
		if s.Odyssey {
			s.BossTarget, s.BossCheckRequested = 0, false
		}
		if s.PrimevalRoad != nil && room.ID != s.Dungeon.ClearMap {
			s.originBranch = room.ID
		}
		s.Loaded = false
		s.Dead = s.RoomDead[room.ID]
		var packets []Packet
		if ack {
			packets = append(packets, Packet{"tutorial_room_transition_ack", 1, 45, []byte{1}})
		}
		packets = append(packets, fatigue...)
		return append(packets, Packet{"tutorial_next_room", 0, 29, body}), nil
	}
	return nil, fmt.Errorf("room absent from source tutorial maze")
}

// Start 开始本副本并返回客户端进图所需的推送:疲劳(NOTI36,仅普通副本)、
// 副本信息(NOTI28)和起始地图(NOTI29)。CMD16 路径在其前面再加选图应答;
// “开始下个任务”路径(结果窗 CMD72 {1,1,1})没有 CMD16,由服务端直接推送这组
// 通知(当前客户端 146e64e60 对 action 1 只显示提示并等待,v70 实测之后不再发
// 任何选图请求)。
func (s *Session) Start() ([]Packet, error) {
	if !s.Gate || s.Active {
		return nil, fmt.Errorf("dungeon start requires an unstarted gated session")
	}
	if s.Odyssey {
		if err := s.prepareOdyssey(); err != nil {
			return nil, err
		}
	}
	var seed uint32
	if e := binary.Read(rand.Reader, binary.LittleEndian, &seed); e != nil {
		return nil, e
	}
	room := s.Room
	if room.DynamicBoss != 0 {
		if !s.Raid {
			return nil, fmt.Errorf("dynamic legion spawn outside raid")
		}
		if _, err := gamewire.LegionDynamicMonsters(room); err != nil {
			return nil, err
		}
		room.Monsters = nil
	}
	body, e := gamewire.StartMap(room, seed)
	if e != nil {
		return nil, e
	}
	fatigue, e := s.spendRoomFatigue(s.Room)
	if e != nil {
		return nil, e
	}
	s.Active = true
	s.StartedAt = time.Now()
	info := gamewire.DungeonInfo(s.Dungeon, uint64(seed))
	if s.Training || s.Dungeon.TrainingRoom {
		info[8], info[9] = s.Dungeon.Start[0], s.Dungeon.Start[1]
		info[12], info[16] = 1, 1
	}
	if s.Odyssey {
		info[4] = s.odysseyMaze.Difficulty
	}
	packets := append(fatigue, Packet{"tutorial_dungeon_info", 0, 28, info})
	if r := s.Order; r != nil && s.PrimevalRoad == nil && s.Dungeon.ID != 100005014 {
		packets = append(packets, Packet{"order_boundary_reward", 0, 2853, gamewire.OrderBoundaryReward(r.PrimerGrade, r.OathGrade, r.RewardBoostIndex)})
	}
	return append(packets, Packet{"tutorial_start_map", 0, 29, body}), nil
}

func (s *Session) spendRoomFatigue(room catalog.Room) ([]Packet, error) {
	// Primeval Road returns to the start cell after its origin sequence.
	// Only Start pays the admission, even if daily fatigue reset in between.
	if (s.PrimevalRoad != nil || s.Odyssey) && s.Active {
		return nil, nil
	}
	if !s.Normal || s.Dungeon.NoFatigue || s.Dungeon.FatigueStartOnly && [2]byte{room.X, room.Y} != s.Dungeon.Start {
		return nil, nil
	}
	if s.Store == nil || s.Role == 0 || s.Run == "" || s.FatigueLimit == 0 {
		return nil, fmt.Errorf("normal dungeon fatigue owner missing")
	}
	if s.Dungeon.EntryFatigue != 0 {
		if s.Odyssey {
			if s.odysseyMaze == nil || len(s.EntryCosts) != 0 || len(s.Dungeon.EntryCosts) != 0 {
				return nil, fmt.Errorf("invalid odyssey admission")
			}
		} else if s.PrimevalRoad != nil && s.Dungeon.ID == catalog.PrimevalRoadDungeonID {
			if len(s.EntryCosts) != 0 {
				return nil, fmt.Errorf("unexpected primeval ticket charge")
			}
		} else if (!s.Dungeon.SeaRoute567() && len(s.EntryCosts) == 0) || len(s.EntryCosts) != len(s.Dungeon.EntryCosts) {
			return nil, fmt.Errorf("missing dungeon entry costs")
		}
		receipt, err := s.Store.ChargeDungeonEntry(context.Background(), s.Role, s.Run, s.Dungeon.EntryFatigue, s.EntryCosts)
		if err != nil {
			return nil, err
		}
		s.FatigueUsed, s.FatigueLimit = receipt.Used, receipt.Limit
		var packets []Packet
		for _, item := range receipt.Items {
			row := gamewire.StoredItemRecord(item)
			if item.Quantity == 0 {
				row = gamewire.EmptyItemRecord(item.Slot)
			}
			packets = append(packets, Packet{"dungeon_ticket_updated", 0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)})
		}
		return append(packets, Packet{"fatigue_updated", 0, 36, gamewire.FatigueState(receipt.Used, receipt.Limit)}), nil
	}
	if s.Dungeon.SeaRoute567() && s.Dungeon.SeaRoomFatigue567 > 0 {
		// Source room cost, capped by remaining daily fatigue at admission;
		// an active run can finish after its last fatigue point is spent.
		if s.Active && s.FatigueUsed >= s.FatigueLimit {
			return nil, nil
		}
		receipt, err := s.Store.ChargeDungeonEntry(context.Background(), s.Role, fmt.Sprintf("%s-sea-room-%d", s.Run, room.ID), s.Dungeon.SeaRoomFatigue567, nil)
		if err != nil {
			return nil, err
		}
		s.FatigueUsed, s.FatigueLimit = receipt.Used, receipt.Limit
		return []Packet{{"fatigue_updated", 0, 36, gamewire.FatigueState(receipt.Used, receipt.Limit)}}, nil
	}
	used, limit, _, err := s.Store.SpendFatigue(context.Background(), s.Role, fmt.Sprintf("fatigue:%s:%d", s.Run, room.ID), 1)
	if err != nil {
		return nil, err
	}
	s.FatigueUsed, s.FatigueLimit = used, limit
	return []Packet{{"fatigue_updated", 0, 36, gamewire.FatigueState(used, limit)}}, nil
}

func (s *Session) completeBoss() ([]Packet, error) {
	if s.Dungeon.ID == catalog.EpilogueDungeon567 && s.Dungeon.QuestID == catalog.EpilogueQuest567 && s.CinematicOnly {
		if !s.EpilogueSettled567 && s.Loaded && s.Room.ID == catalog.EpilogueLastMap567 && s.EpilogueMovies567[s.Room.ID] && s.BossTarget != 0 && s.Dead[s.BossTarget] && s.OnClear != nil {
			if e := s.OnClear(s.Room.ID); e != nil {
				return nil, e
			}
			s.EpilogueSettled567 = true
		}
		return nil, nil
	}
	if s.CinematicOnly || s.Raid || s.Completed || s.BossTarget == 0 || !s.Dead[s.BossTarget] {
		return nil, nil
	}
	// A cinematic dummy boss in an earlier layer is not the quest clear map.
	// Never open settlement until the PVF objective's actual map was entered.
	if s.Dungeon.ClearMap != 0 && s.Room.ID != s.Dungeon.ClearMap {
		return nil, nil
	}
	if s.Odyssey {
		if !s.odysseyReady() {
			return nil, nil
		}
	} else {
		for _, m := range s.Room.Monsters {
			if m.Rank == 3 && !s.Dead[uint16(4096+m.Row)] {
				return nil, nil
			}
		}
		for _, a := range s.Room.AICharacters {
			if a.Rank == 3 && !a.Friendly && !s.Dead[uint16(12288+a.Row)] {
				return nil, nil
			}
		}
		for _, row := range s.Room.BossFocusRows {
			if !s.Dead[uint16(4096+row)] {
				return nil, nil
			}
		}
	}
	if s.OnClear != nil {
		if e := s.OnClear(s.Room.ID); e != nil {
			return nil, e
		}
	}
	if s.PrimevalRoad != nil && s.Store != nil {
		if err := s.Store.RoadSearchClear(context.Background(), s.Role, s.Run, s.PrimevalRoad, time.Now()); err != nil {
			return nil, err
		}
	}
	s.Completed = true
	var packets []Packet
	if s.Odyssey {
		packets, s.odysseyClearPending = s.odysseyClearPending, nil
	}
	if s.BossCheckRequested {
		packets = append(packets, Packet{"quest_dungeon_boss_confirmed", 0, 115, binary.LittleEndian.AppendUint16([]byte{1, 1}, s.BossTarget)})
	}
	if s.Order != nil {
		if first := s.orderStateID(); s.PrimevalRoad == nil && first != 0 {
			packets = append(packets, Packet{"order_cleared", 0, first, s.orderAbyssState(true)})
		}
		return append(packets, Packet{"order_clear_enabled", 0, 31, gamewire.OrderClearNotice(uint32(time.Since(s.StartedAt).Milliseconds()))}), nil
	}
	return append(packets, Packet{"quest_dungeon_clear_enabled", 0, 31, make([]byte, 4)}), nil
}
