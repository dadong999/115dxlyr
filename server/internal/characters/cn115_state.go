package characters

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// This file holds the persistence the CN115 protocol handlers in
// cmd/channelprobe/cn115_ops*.go need. Every method mirrors the C# store named
// in its comment, including the cases where C# rejects the request.

// ---------------------------------------------------------------------------
// C972 gold carry (Cn110GoldCarryStore)
// ---------------------------------------------------------------------------

// GoldCarryExpansionCost mirrors Cn115BootstrapOptions.GoldCarryExpansionCost.
const GoldCarryExpansionCost = 5000000

// GoldCarryMinLevel mirrors the `level>=60` gate in Cn110GoldCarryStore.Expand.
const GoldCarryMinLevel = 60

// GoldCarryStateOpaque mirrors Cn115BootstrapOptions.GoldCarryStateOpaqueHex,
// the five presentation bytes carried by the N938 restore frame.
var GoldCarryStateOpaque = []byte{0x3e, 0x74, 0x5e, 0x7a, 0x40}

var (
	ErrGoldCarryRequest = errors.New("invalid gold carry request")
	ErrGoldCarryOwner   = errors.New("gold carry owner missing")
	ErrGoldCarryTier    = errors.New("gold carry tier is not the next tier")
	ErrGoldCarryGold    = errors.New("insufficient gold for gold carry expansion")
)

const goldCarrySchema = `CREATE TABLE IF NOT EXISTS character_gold_carry_cn(
character_id INTEGER PRIMARY KEY,
tier INTEGER NOT NULL CHECK(tier BETWEEN 1 AND 16))`

// GoldCarryTier returns the saved tier, or 0 when the character never expanded.
// It mirrors Cn110GoldCarryStore.Tier, which yields null for an unowned row and
// the handler turns that into "Gold carry owner missing".
func (s *Store) GoldCarryTier(ctx context.Context, role int64) (byte, error) {
	if _, e := s.db.ExecContext(ctx, goldCarrySchema); e != nil {
		return 0, e
	}
	var tier int
	e := s.db.QueryRowContext(ctx, `SELECT tier FROM character_gold_carry_cn WHERE character_id=?`, role).Scan(&tier)
	if e == sql.ErrNoRows {
		return 0, nil
	}
	if e != nil {
		return 0, e
	}
	return byte(tier), nil
}

// ExpandGoldCarry mirrors Cn110GoldCarryStore.Expand: the target must be exactly
// one above the saved tier, the wallet must cover the fee, and the wallet debit
// and tier write commit together. A replayed operation key returns the stored
// response without charging a second time.
func (s *Store) ExpandGoldCarry(ctx context.Context, role int64, operationKey string, target byte) (byte, bool, error) {
	if role <= 0 || operationKey == "" || len(operationKey) > 128 || target < 1 || target > 16 {
		return 0, false, ErrGoldCarryRequest
	}
	for _, q := range []string{
		goldCarrySchema,
		`CREATE TABLE IF NOT EXISTS item_use_replay(character_id INTEGER NOT NULL,operation_key TEXT NOT NULL,request_hash BLOB NOT NULL,response BLOB NOT NULL,created_at TEXT NOT NULL,PRIMARY KEY(character_id,operation_key))`,
		`CREATE TABLE IF NOT EXISTS wallets(character_id INTEGER PRIMARY KEY,gold INTEGER NOT NULL DEFAULT 0)`,
	} {
		if _, e := s.db.ExecContext(ctx, q); e != nil {
			return 0, false, e
		}
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return 0, false, e
	}
	defer tx.Rollback()

	var level int
	if e = tx.QueryRowContext(ctx, `SELECT level FROM characters WHERE id=?`, role).Scan(&level); e != nil {
		if e == sql.ErrNoRows {
			return 0, false, ErrGoldCarryOwner
		}
		return 0, false, e
	}
	if level < GoldCarryMinLevel {
		return 0, false, ErrGoldCarryOwner
	}

	hash := goldCarryRequestHash(target)
	var storedHash, storedResponse []byte
	e = tx.QueryRowContext(ctx, `SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?`,
		role, operationKey).Scan(&storedHash, &storedResponse)
	if e == nil {
		if !bytesEqual(storedHash, hash) {
			return 0, false, fmt.Errorf("gold carry operation key already belongs to a different request")
		}
		if e = tx.Commit(); e != nil {
			return 0, false, e
		}
		return target, true, nil
	}
	if e != sql.ErrNoRows {
		return 0, false, e
	}

	var current int
	if e = tx.QueryRowContext(ctx, `SELECT coalesce((SELECT tier FROM character_gold_carry_cn WHERE character_id=?),0)`, role).Scan(&current); e != nil {
		return 0, false, e
	}
	if current+1 != int(target) {
		return 0, false, ErrGoldCarryTier
	}
	res, e := tx.ExecContext(ctx, `UPDATE wallets SET gold=gold-? WHERE character_id=? AND gold>=?`,
		GoldCarryExpansionCost, role, GoldCarryExpansionCost)
	if e != nil {
		return 0, false, e
	}
	if n, err := res.RowsAffected(); err == nil && n != 1 {
		return 0, false, ErrGoldCarryGold
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO character_gold_carry_cn(character_id,tier) VALUES(?,?)
		ON CONFLICT(character_id) DO UPDATE SET tier=excluded.tier`, role, int(target)); e != nil {
		return 0, false, e
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at) VALUES(?,?,?,?,?)`,
		role, operationKey, hash, goldCarryReplayResponse(target), time.Now().UTC().Format(time.RFC3339Nano)); e != nil {
		return 0, false, e
	}
	if e = tx.Commit(); e != nil {
		return 0, false, e
	}
	return target, false, nil
}

// goldCarryRequestHash mirrors SHA256.HashData(new byte[] { target }).
func goldCarryRequestHash(target byte) []byte {
	sum := sha256.Sum256([]byte{target})
	return sum[:]
}

func goldCarryReplayResponse(target byte) []byte {
	body := make([]byte, 8)
	body[0] = 1
	body[1] = target
	return body
}

// ---------------------------------------------------------------------------
// C1015/C1016/C1017 collect box (Cn115CollectBoxHandler)
// ---------------------------------------------------------------------------

// CollectBoxRow mirrors the private CollectBoxRow record of the C# handler.
type CollectBoxRow struct {
	Box   int
	Slot  int
	Item  uint32
	State []byte
}

const collectBoxSchema = `CREATE TABLE IF NOT EXISTS account_collectbox_cn(
account TEXT NOT NULL,
box_index INTEGER NOT NULL,
slot_index INTEGER NOT NULL,
item_id INTEGER NOT NULL,
state BLOB NOT NULL,
PRIMARY KEY(account,box_index,slot_index))`

const collectBoxSelectionSchema = `CREATE TABLE IF NOT EXISTS account_collectbox_selection_cn(
account TEXT PRIMARY KEY,
selected_box INTEGER NOT NULL DEFAULT 0,
revision INTEGER NOT NULL DEFAULT 0)`

// CollectBoxRows mirrors Cn115CollectBoxHandler.ReadRows.
func (s *Store) CollectBoxRows(ctx context.Context, account string) ([]CollectBoxRow, error) {
	if _, e := s.db.ExecContext(ctx, collectBoxSchema); e != nil {
		return nil, e
	}
	rows, e := s.db.QueryContext(ctx,
		`SELECT box_index,slot_index,item_id,state FROM account_collectbox_cn WHERE account=? ORDER BY box_index,slot_index`, account)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []CollectBoxRow
	for rows.Next() {
		var r CollectBoxRow
		var item int64
		if e = rows.Scan(&r.Box, &r.Slot, &item, &r.State); e != nil {
			return nil, e
		}
		r.Item = uint32(item)
		out = append(out, r)
	}
	return out, rows.Err()
}

// CollectBoxSelection mirrors Cn115CollectBoxHandler.ReadSelected: a stored
// selection wins, otherwise the box holding the most registered beads is
// adopted and persisted. fallback is the lowest known box index.
func (s *Store) CollectBoxSelection(ctx context.Context, account string, fallback int) (int, error) {
	if _, e := s.db.ExecContext(ctx, collectBoxSelectionSchema); e != nil {
		return 0, e
	}
	var selected int
	e := s.db.QueryRowContext(ctx, `SELECT selected_box FROM account_collectbox_selection_cn WHERE account=?`, account).Scan(&selected)
	if e == nil {
		if selected < 0 {
			return 0, nil
		}
		return selected, nil
	}
	if e != sql.ErrNoRows {
		return 0, e
	}
	rows, e := s.CollectBoxRows(ctx, account)
	if e != nil {
		return 0, e
	}
	counts := map[int]int{}
	for _, r := range rows {
		counts[r.Box]++
	}
	initial, best := 0, 0
	for box, n := range counts {
		if n > best || (n == best && box < initial) {
			initial, best = box, n
		}
	}
	if initial == 0 {
		initial = fallback
	}
	if e = s.SaveCollectBoxSelection(ctx, account, initial); e != nil {
		return 0, e
	}
	return initial, nil
}

// SaveCollectBoxSelection mirrors Cn115CollectBoxHandler.SaveSelected.
func (s *Store) SaveCollectBoxSelection(ctx context.Context, account string, box int) error {
	if _, e := s.db.ExecContext(ctx, collectBoxSelectionSchema); e != nil {
		return e
	}
	_, e := s.db.ExecContext(ctx, `INSERT INTO account_collectbox_selection_cn(account,selected_box,revision) VALUES(?,?,1)
		ON CONFLICT(account) DO UPDATE SET selected_box=excluded.selected_box,revision=revision+1`, account, box)
	return e
}

var (
	ErrCollectBoxItem   = errors.New("collect box item is not in the box")
	ErrCollectBoxFull   = errors.New("collect box is full")
	ErrCollectBoxSource = errors.New("collect box source is missing")
	ErrCollectBoxBag    = errors.New("collect box removal needs a free bag slot")
)

// AddCollectBox mirrors Cn115CollectBoxHandler.AddAsync: one bead leaves the
// source stack and is registered in the first free box slot, atomically.
func (s *Store) AddCollectBox(ctx context.Context, account string, role int64, box, sourceSpace int, sourceSlot uint16, item uint32, boxItems []uint32, boxSize int) (int, error) {
	if !containsUint32(boxItems, item) {
		return 0, ErrCollectBoxItem
	}
	rows, e := s.CollectBoxRows(ctx, account)
	if e != nil {
		return 0, e
	}
	used := map[int]bool{}
	for _, r := range rows {
		if r.Box == box {
			used[r.Slot] = true
		}
	}
	slot := -1
	for i := 0; i < boxSize; i++ {
		if !used[i] {
			slot = i
			break
		}
	}
	if slot < 0 {
		return 0, ErrCollectBoxFull
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	var itemID int64
	var state []byte
	if sourceSpace == 0 {
		e = tx.QueryRowContext(ctx, `SELECT i.id,g.state FROM items i JOIN item_growth g ON g.item_id=i.id AND g.character_id=i.character_id
			WHERE i.character_id=? AND i.space=? AND i.slot=? AND i.template=?`, role, sourceSpace, int(sourceSlot), item).Scan(&itemID, &state)
	} else {
		return 0, ErrCollectBoxSource
	}
	if e == sql.ErrNoRows {
		return 0, ErrCollectBoxSource
	}
	if e != nil {
		return 0, e
	}
	if len(state) != 212 {
		return 0, ErrCollectBoxSource
	}
	count := leUint32(state[6:10])
	if count == 0 {
		return 0, ErrCollectBoxSource
	}
	if count == 1 {
		if _, e = tx.ExecContext(ctx, `DELETE FROM items WHERE id=? AND character_id=?`, itemID, role); e != nil {
			return 0, e
		}
		if _, e = tx.ExecContext(ctx, `DELETE FROM item_growth WHERE item_id=? AND character_id=?`, itemID, role); e != nil {
			return 0, e
		}
	} else {
		next := append([]byte(nil), state...)
		putLEUint32(next[6:10], count-1)
		if _, e = tx.ExecContext(ctx, `UPDATE item_growth SET state=?,updated_at=? WHERE item_id=? AND character_id=?`,
			next, time.Now().UTC().Format(time.RFC3339Nano), itemID, role); e != nil {
			return 0, e
		}
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO account_collectbox_cn(account,box_index,slot_index,item_id,state) VALUES(?,?,?,?,?)`,
		account, box, slot, int64(item), state); e != nil {
		return 0, e
	}
	if e = tx.Commit(); e != nil {
		return 0, e
	}
	return slot, nil
}

// RemoveCollectBox mirrors Cn115CollectBoxHandler.RemoveAsync: the registered
// bead returns to the first free bag slot with a stack of one.
func (s *Store) RemoveCollectBox(ctx context.Context, account string, role int64, box int, item uint32) (uint16, int, error) {
	rows, e := s.CollectBoxRows(ctx, account)
	if e != nil {
		return 0, 0, e
	}
	found := false
	var row CollectBoxRow
	for _, r := range rows {
		if r.Box == box && r.Item == item {
			row, found = r, true
			break
		}
	}
	if !found {
		return 0, 0, fmt.Errorf("collect box item is not registered")
	}
	items, e := s.Items(ctx, role)
	if e != nil {
		return 0, 0, e
	}
	used := map[uint16]bool{}
	for _, it := range items {
		if it.Space == 0 {
			used[it.Slot] = true
		}
	}
	free := -1
	for i := 0; i < 56; i++ {
		if !used[uint16(i)] {
			free = i
			break
		}
	}
	if free < 0 {
		return 0, 0, ErrCollectBoxBag
	}
	state := append([]byte(nil), row.State...)
	if len(state) != 212 {
		return 0, 0, fmt.Errorf("collect box state is incomplete")
	}
	putLEUint16(state[0:2], uint16(free))
	putLEUint32(state[6:10], 1)
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return 0, 0, e
	}
	defer tx.Rollback()
	res, e := tx.ExecContext(ctx, `INSERT INTO items(character_id,space,slot,template,durability,origin) VALUES(?,0,?,?,0,?)`,
		role, free, int64(item), fmt.Sprintf("collectbox-remove:%s:%d:%d:%d", account, box, row.Slot, time.Now().UnixNano()))
	if e != nil {
		return 0, 0, e
	}
	itemID, e := res.LastInsertId()
	if e != nil {
		return 0, 0, e
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?)`,
		itemID, role, state, time.Now().UTC().Format(time.RFC3339Nano)); e != nil {
		return 0, 0, e
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM account_collectbox_cn WHERE account=? AND box_index=? AND slot_index=?`,
		account, box, row.Slot); e != nil {
		return 0, 0, e
	}
	if e = tx.Commit(); e != nil {
		return 0, 0, e
	}
	return uint16(free), row.Slot, nil
}

// ---------------------------------------------------------------------------
// C236/C240 expert machine (Cn110ExpertMachineHandler)
// ---------------------------------------------------------------------------

var (
	ErrExpertMachineJob   = errors.New("character has no disassembler profession")
	ErrExpertMachineRule  = errors.New("no disassembler rule for the saved machine")
	ErrExpertMachineState = errors.New("machine needs no repair or has invalid endurance")
	ErrExpertMachineGrade = errors.New("no next disassembler grade")
	ErrExpertMachineLevel = errors.New("machine must be repaired and below the available professional level")
	ErrExpertMachineGold  = errors.New("insufficient machine maintenance gold")
)

// ExpertMachineRule mirrors Cn110ExpertMachineCatalog.RepairRule.
type ExpertMachineRule struct {
	FullCost  uint32
	Endurance uint32
}

// ExpertMachineState mirrors the machine fields of Cn110ExpertJobState.
type ExpertMachineState struct {
	Job          byte
	MachineLevel uint32
	Endurance    uint32
	Experience   uint32
}

// ExpertMachineRepair mirrors Cn110ExpertMachineCatalog.Repair. Native 1303590
// subtracts the FLOOR of the remaining fraction from the full price.
func ExpertMachineRepair(rules []ExpertMachineRule, before ExpertMachineState) (cost, endurance uint32, err error) {
	if before.Job != 3 || before.MachineLevel == 0 || int(before.MachineLevel) > len(rules) {
		return 0, 0, ErrExpertMachineRule
	}
	rule := rules[before.MachineLevel-1]
	if before.Endurance >= rule.Endurance {
		return 0, 0, ErrExpertMachineState
	}
	cost = rule.FullCost - uint32(uint64(before.Endurance)*uint64(rule.FullCost)/uint64(rule.Endurance))
	return cost, rule.Endurance, nil
}

// ExpertMachineUpgrade mirrors Cn110ExpertMachineCatalog.Upgrade.
func ExpertMachineUpgrade(repairs []ExpertMachineRule, upgrades []uint32, before ExpertMachineState, jobLevel uint32) (cost, level, endurance uint32, err error) {
	if before.Job != 3 || before.MachineLevel == 0 || int(before.MachineLevel) >= len(upgrades) {
		return 0, 0, 0, ErrExpertMachineGrade
	}
	index := int(before.MachineLevel)
	if before.Endurance != repairs[index-1].Endurance || before.MachineLevel >= jobLevel {
		return 0, 0, 0, ErrExpertMachineLevel
	}
	return upgrades[index], before.MachineLevel + 1, repairs[index].Endurance, nil
}

// ExpertMachine persists the machine grade and endurance alongside the expert
// profession row, mirroring the expertJob argument of EnhanceOnce.
func (s *Store) ExpertMachine(ctx context.Context, role int64) (ExpertMachineState, error) {
	var out ExpertMachineState
	if _, e := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS expert_machine_cn(
		character_id INTEGER PRIMARY KEY,machine_level INTEGER NOT NULL,endurance INTEGER NOT NULL,experience INTEGER NOT NULL DEFAULT 0)`); e != nil {
		return out, e
	}
	var job int
	e := s.db.QueryRowContext(ctx, `SELECT kind FROM expert_job_v121 WHERE character_id=?`, role).Scan(&job)
	if e == sql.ErrNoRows {
		return out, ErrExpertMachineJob
	}
	if e != nil {
		return out, e
	}
	out.Job = byte(job)
	var level, endurance, experience int64
	e = s.db.QueryRowContext(ctx, `SELECT machine_level,endurance,experience FROM expert_machine_cn WHERE character_id=?`, role).
		Scan(&level, &endurance, &experience)
	if e == sql.ErrNoRows {
		return out, nil
	}
	if e != nil {
		return out, e
	}
	out.MachineLevel, out.Endurance, out.Experience = uint32(level), uint32(endurance), uint32(experience)
	return out, nil
}

// SaveExpertMachine commits a maintenance quote: the wallet debit and the new
// machine row land in one transaction, mirroring items.EnhanceOnce(..., expertJob:).
func (s *Store) SaveExpertMachine(ctx context.Context, role int64, cost uint32, after ExpertMachineState) (uint32, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `INSERT OR IGNORE INTO wallets(character_id,gold) VALUES(?,0)`, role); e != nil {
		return 0, e
	}
	if cost > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE wallets SET gold=gold-? WHERE character_id=? AND gold>=?`, cost, role, cost)
		if err != nil {
			return 0, err
		}
		if n, err := res.RowsAffected(); err == nil && n != 1 {
			return 0, ErrExpertMachineGold
		}
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO expert_machine_cn(character_id,machine_level,endurance,experience) VALUES(?,?,?,?)
		ON CONFLICT(character_id) DO UPDATE SET machine_level=excluded.machine_level,endurance=excluded.endurance,experience=excluded.experience`,
		role, int64(after.MachineLevel), int64(after.Endurance), int64(after.Experience)); e != nil {
		return 0, e
	}
	var balance uint64
	if e = tx.QueryRowContext(ctx, `SELECT gold FROM wallets WHERE character_id=?`, role).Scan(&balance); e != nil {
		return 0, e
	}
	if e = tx.Commit(); e != nil {
		return 0, e
	}
	return uint32(balance), nil
}

// ---------------------------------------------------------------------------
// small shared helpers
// ---------------------------------------------------------------------------

func containsUint32(list []uint32, v uint32) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func leUint32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func putLEUint32(b []byte, v uint32) {
	b[0], b[1], b[2], b[3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
}

func putLEUint16(b []byte, v uint16) {
	b[0], b[1] = byte(v), byte(v>>8)
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// account lookup and the R130 economic replay key
// ---------------------------------------------------------------------------

// AccountOf returns the account that owns a character.
func (s *Store) AccountOf(ctx context.Context, role int64) (string, error) {
	var account string
	e := s.db.QueryRowContext(ctx, `SELECT account FROM characters WHERE id=?`, role).Scan(&account)
	if e == sql.ErrNoRows {
		return "", nil
	}
	return account, e
}

const economicReplaySchema = `CREATE TABLE IF NOT EXISTS cn110_economic_wire_r130(
account_id TEXT NOT NULL, character_id INTEGER NOT NULL, family TEXT NOT NULL,
sequence INTEGER NOT NULL, fingerprint BLOB NOT NULL CHECK(length(fingerprint)=32),
operation_key TEXT NOT NULL, expires_at INTEGER NOT NULL,
PRIMARY KEY(account_id,character_id,family,sequence))`

// EconomicReplayKey mirrors Cn110EconomicWireReplayR130.Resolve. The packet
// sequence is transport-scoped and reused after a reconnect, so an exact live
// retry keeps its original key while a different request under the same
// sequence is rebound to a fresh key. Keys expire after 900 seconds.
func (s *Store) EconomicReplayKey(ctx context.Context, account string, role int64, family string, sequence uint16, request []byte) (string, error) {
	if account == "" || role <= 0 || family == "" || len(family) > 40 || len(request) == 0 || len(request) > 65536 {
		return "", fmt.Errorf("economic replay store is unavailable")
	}
	if _, e := s.db.ExecContext(ctx, economicReplaySchema); e != nil {
		return "", e
	}
	sum := sha256.Sum256(request)
	hash := sum[:]
	now := time.Now().UTC().Unix()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	var storedHash []byte
	var key string
	var expires int64
	e = tx.QueryRowContext(ctx, `SELECT fingerprint,operation_key,expires_at FROM cn110_economic_wire_r130
		WHERE account_id=? AND character_id=? AND family=? AND sequence=?`, account, role, family, int(sequence)).
		Scan(&storedHash, &key, &expires)
	if e == nil {
		if expires >= now && bytesEqual(storedHash, hash) {
			if e = tx.Commit(); e != nil {
				return "", e
			}
			return key, nil
		}
	} else if e != sql.ErrNoRows {
		return "", e
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM cn110_economic_wire_r130
		WHERE account_id=? AND character_id=? AND family=? AND sequence=?`, account, role, family, int(sequence)); e != nil {
		return "", e
	}
	created := fmt.Sprintf("r130:%s:%d:%s", family, role, newReplayNonce())
	if _, e = tx.ExecContext(ctx, `INSERT INTO cn110_economic_wire_r130(account_id,character_id,family,sequence,fingerprint,operation_key,expires_at)
		VALUES(?,?,?,?,?,?,?)`, account, role, family, int(sequence), hash, created, now+900); e != nil {
		return "", e
	}
	if e = tx.Commit(); e != nil {
		return "", e
	}
	return created, nil
}

func newReplayNonce() string {
	var raw [16]byte
	if _, e := rand.Read(raw[:]); e != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw[:])
}
