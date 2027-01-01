package characters

import (
	"context"
	"dnflocal/internal/catalog"
	"encoding/binary"
	"fmt"
	"time"
)

// BoosterReward 是一次开箱开出的物品:落位所需的全部信息由调用方从当前 PVF 的
// 商店/物品目录取(种类、堆叠上限、该放哪一页、耐久)。
type BoosterReward struct {
	Reinforcement, Forge byte
	Enchant              uint32
	GradeSeed            uint32
	CreatureKind         string // verified [creature] or artifact; goes to the pet inventory
	CheckAlreadyOwn      bool   // [check already own] on a booster yielding an individual item
	BoundSoul            bool   // [ban tradable soul by disjoint] on selected gear
	Avatar               bool
	Template             uint32
	Count                uint32
	Stackable            bool
	StackLimit           uint32
	Durability           uint16
	SlotMin              uint16
	SlotMax              uint16
}

// BoosterGranted 是一次开箱真正发到手的一条:模板号、**这次开出**的数量、落在哪一格。
// Count 是这一条发出去的数量,不是落位后那一摞的总数——背包里已经有同种物品时,
// 落位后的总数会更大(实测:10002617 原本 1 个,再开出 1 个后那一摞变成 2),
// 而客户端的结果窗与应答要显示的是**这次开出多少**。
type BoosterGranted struct {
	Template uint32
	Count    uint32
	Slot     uint16
}

// BoosterUse 是一次"使用开箱道具"的完整请求。
type BoosterUse struct {
	Batch         *BoosterBatch567
	DoubleJar     bool   // two separate draws from a verified legacy jar
	Count         uint32 // number of boxes; zero retains the legacy one-box caller
	Role          int64
	Origin        string
	Slot          uint16 // 开箱道具所在格
	Template      uint32 // 开箱道具模板号
	Material      uint32 // [need material] 的材料模板号,0 表示不额外消耗
	MaterialCount uint32
	Rewards       []BoosterReward
}

// UseBooster 在一个事务里完成开箱:扣掉一个开箱道具、按 [need material] 扣材料、
// 把开出的物品写进存档。奖励由调用方按 PVF 的权重表抽好传入,本函数不认识具体物品,
// 也不在这里掷骰子——掷骰放在调用方,便于离线重放时固定种子复核。
func (s *Store) UseBooster(ctx context.Context, u BoosterUse) (Item, []BoosterGranted, error) {
	usedItem := Item{Slot: u.Slot, Template: u.Template}
	var granted []BoosterGranted
	if u.Template == 0 {
		return usedItem, nil, fmt.Errorf("booster template is required")
	}
	if u.Count == 0 {
		u.Count = 1
	}
	if (u.Batch == nil && u.Count > 100 || u.Batch != nil && !u.Batch.ValidFor(u.Template, u.Count)) || len(u.Rewards) == 0 || u.Material == u.Template {
		return usedItem, nil, fmt.Errorf("invalid booster transaction")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return usedItem, nil, e
	}
	defer tx.Rollback()
	if u.Batch != nil {
		if e = boosterTable567(ctx, tx); e != nil {
			return usedItem, nil, e
		}
		prior, grants, found, err := boosterReplayTx567(ctx, tx, u.Role, u.Batch.Key, u.Slot, u.Count)
		if err != nil {
			return usedItem, nil, err
		}
		if found {
			if prior.Template != u.Template {
				return usedItem, nil, fmt.Errorf("booster replay template conflict")
			}
			return prior, grants, tx.Commit()
		}
	}
	if e = tx.QueryRowContext(ctx, "SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=?",
		u.Role, u.Slot, u.Template).Scan(&usedItem.Quantity); e != nil {
		return usedItem, nil, e
	}
	if usedItem.Quantity < u.Count {
		return usedItem, nil, fmt.Errorf("empty booster stack")
	}
	if u.DoubleJar {
		if u.Count != 1 || len(u.Rewards) != 2 || s.devilContracts == nil || !s.devilContracts.DoubleJars[u.Template] {
			return usedItem, nil, fmt.Errorf("invalid double jar")
		}
		if e = s.useDevil(ctx, tx, u.Role, catalog.DevilJar, time.Now().Unix()); e != nil {
			return usedItem, nil, e
		}
	}
	if u.Material != 0 {
		if u.MaterialCount == 0 {
			return usedItem, nil, fmt.Errorf("material count is required")
		}
		rows, e := tx.QueryContext(ctx, "SELECT slot, quantity FROM carried_stacks_cn WHERE character_id=? AND template=? ORDER BY quantity DESC", u.Role, u.Material)
		if e != nil {
			return usedItem, nil, e
		}
		type stack struct {
			slot     uint16
			quantity uint32
		}
		var stacks []stack
		var total uint64
		for rows.Next() {
			var st stack
			if e = rows.Scan(&st.slot, &st.quantity); e != nil {
				rows.Close()
				return usedItem, nil, e
			}
			stacks = append(stacks, st)
			total += uint64(st.quantity)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return usedItem, nil, e
		}
		if total < uint64(u.MaterialCount) {
			return usedItem, nil, &MissingMaterialError{Template: u.Material, Have: total, Need: uint64(u.MaterialCount)}
		}
		remaining := u.MaterialCount
		for _, st := range stacks {
			if remaining == 0 {
				break
			}
			take := st.quantity
			if take > remaining {
				take = remaining
			}
			remaining -= take
			if IsSharedSlotCN(st.slot) {
				if _, e = debitSharedCN(ctx, tx, u.Role, st.slot, u.Material, take); e != nil {
					return usedItem, nil, e
				}
				continue
			}
			if take == st.quantity {
				if _, e = tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND slot=?", u.Role, st.slot); e != nil {
					return usedItem, nil, e
				}
				continue
			}
			if _, e = tx.ExecContext(ctx, "UPDATE stackable_items SET quantity=quantity-? WHERE character_id=? AND slot=?", take, u.Role, st.slot); e != nil {
				return usedItem, nil, e
			}
		}
	}
	usedItem.Quantity -= u.Count
	if usedItem.Quantity == 0 {
		if _, e = tx.ExecContext(ctx, "DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=?", u.Role, u.Slot, u.Template); e != nil {
			return usedItem, nil, e
		}
	} else if _, e = tx.ExecContext(ctx, "UPDATE stackable_items SET quantity=? WHERE character_id=? AND slot=? AND template=?",
		usedItem.Quantity, u.Role, u.Slot, u.Template); e != nil {
		return usedItem, nil, e
	}
	if len(u.Rewards) > 0 {
		used, e := usedBagSlots(ctx, tx, u.Role)
		if e != nil {
			return usedItem, nil, e
		}
		for index, r := range u.Rewards {
			if r.Template == 0 || r.Count == 0 {
				return usedItem, nil, fmt.Errorf("booster reward is incomplete")
			}
			growth := r.Reinforcement != 0 || r.Forge != 0 || r.Enchant != 0 || r.GradeSeed != 0
			if growth && (r.Reinforcement > 31 || r.Forge > 8 || r.Enchant == 0xffffffff || r.CreatureKind != "" || r.Stackable || r.Avatar) {
				return usedItem, nil, fmt.Errorf("invalid booster equipment growth")
			}
			if r.Template == 1 && r.Stackable {
				coin, err := reviveCoinsTx(ctx, tx, u.Role, r.Count)
				if err != nil {
					return usedItem, nil, err
				}
				granted = append(granted, BoosterGranted{Template: 1, Count: r.Count, Slot: coin.Slot})
				continue
			}
			if r.CheckAlreadyOwn {
				if r.Stackable || r.Count != 1 {
					return usedItem, nil, fmt.Errorf("invalid ownership check")
				}
				var owned bool
				if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM items WHERE character_id=? AND template=?)", u.Role, r.Template).Scan(&owned); e != nil {
					return usedItem, nil, e
				}
				if owned {
					return usedItem, nil, fmt.Errorf("角色已拥有该奖励，礼盒和材料已保留")
				}
			}
			if r.CreatureKind != "" {
				if r.Count != 1 || r.Avatar || r.Stackable || u.Origin == "" {
					return usedItem, nil, fmt.Errorf("invalid creature booster reward")
				}
				origin := fmt.Sprintf("%s:%d", u.Origin, index)
				if e = grantCreatureTx(ctx, tx, u.Role, r.Template, r.CreatureKind, r.Durability, origin); e != nil {
					return usedItem, nil, e
				}
				grant := BoosterGranted{Template: r.Template, Count: 1}
				if e = tx.QueryRowContext(ctx, "SELECT slot FROM items WHERE character_id=? AND space=? AND origin=?", u.Role, CreatureSpace, origin).Scan(&grant.Slot); e != nil {
					return usedItem, nil, e
				}
				granted = append(granted, grant)
				continue
			}
			if IsStarShard567(r.Template) {
				if !r.Stackable || r.Avatar {
					return usedItem, nil, fmt.Errorf("invalid booster star shard reward")
				}
				if e = creditStarShard567(ctx, tx, u.Role, r.Template, r.Count); e != nil {
					return usedItem, nil, e
				}
				// S160 reward display serializes only template/count; no bag patch or slot.
				granted = append(granted, BoosterGranted{Template: r.Template, Count: r.Count})
				continue
			}
			if r.Stackable && s.IsShopContract(r.Template) {
				if e = s.grantShopContract(ctx, tx, u.Role, r.Template, r.Count); e != nil {
					return usedItem, nil, e
				}
				granted = append(granted, BoosterGranted{Template: r.Template, Count: r.Count})
				continue
			}
			var row Item
			if r.Stackable {
				if r.SlotMin == 0 || r.SlotMax < r.SlotMin {
					return usedItem, nil, fmt.Errorf("booster reward %d has no sourced bag page", r.Template)
				}
				if u.Batch != nil {
					part, err := placeBoosterStacks567(ctx, tx, u.Role, r.Template, r.Count, r.StackLimit, r.SlotMin, r.SlotMax, used)
					if err != nil {
						return usedItem, nil, err
					}
					granted = append(granted, part...)
					continue
				}
				row, e = placeStackable(ctx, tx, u.Role, r.Template, r.Count, r.StackLimit, r.SlotMin, r.SlotMax, used)
			} else if r.Avatar {
				if r.Count != 1 {
					return usedItem, nil, fmt.Errorf("avatar reward must be individual")
				}
				row, e = placeAvatar(ctx, tx, u.Role, r.Template, fmt.Sprintf("%s:%d", u.Origin, index))
				if e == nil {
					_, e = tx.ExecContext(ctx, "UPDATE items SET durability=? WHERE id=?", r.Durability, row.ID)
					row.Durability = r.Durability
				}
			} else {
				if r.Count != 1 {
					return usedItem, nil, fmt.Errorf("equipment reward must be one per instance")
				}
				row, e = placeEquipment(ctx, tx, u.Role, r.Template, r.Durability, fmt.Sprintf("%s:%d", u.Origin, index), used)
				if e == nil && (r.BoundSoul || growth) {
					// CNDisjoint reads bit 7 of byte 123 for bound souls.
					var state [212]byte
					binary.LittleEndian.PutUint16(state[:], row.Slot)
					binary.LittleEndian.PutUint32(state[2:], row.Template)
					binary.LittleEndian.PutUint16(state[11:], row.Durability)
					binary.LittleEndian.PutUint32(state[6:10], r.GradeSeed)
					state[10], state[87] = r.Reinforcement, r.Forge
					binary.LittleEndian.PutUint32(state[14:18], r.Enchant)
					if r.BoundSoul {
						state[123] = 0x80
					}
					_, e = tx.ExecContext(ctx, "INSERT INTO item_growth(item_id,character_id,state,updated_at) VALUES(?,?,?,?)",
						row.ID, u.Role, state[:], time.Now().UTC().Format(time.RFC3339Nano))
				}
			}
			if e != nil {
				return usedItem, nil, e
			}
			granted = append(granted, BoosterGranted{Template: r.Template, Count: r.Count, Slot: row.Slot})
		}
	}
	if u.Batch != nil {
		if e = saveBoosterBatch567(ctx, tx, u.Role, *u.Batch, usedItem, granted); e != nil {
			return usedItem, nil, e
		}
	}
	return usedItem, granted, tx.Commit()
}
