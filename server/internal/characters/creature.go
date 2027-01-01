package characters

import (
	"context"
	"database/sql"
	"fmt"
)

// CN115 keeps pets in their own inventory. The two ranges are disjoint,
// even though the equipment and the pets share space 7.
const CreatureSpace byte = 7
const creatureSchema = `CREATE TABLE IF NOT EXISTS item_creature(
 creature_key INTEGER PRIMARY KEY AUTOINCREMENT CHECK(creature_key BETWEEN 1 AND 4294967295),
 item_id INTEGER NOT NULL UNIQUE REFERENCES items(id) ON DELETE CASCADE,
 name TEXT NOT NULL, satiety INTEGER NOT NULL DEFAULT 100 CHECK(satiety BETWEEN 0 AND 100),
 experience INTEGER NOT NULL DEFAULT 0 CHECK(experience BETWEEN 0 AND 4294967295),
 level INTEGER NOT NULL DEFAULT 1 CHECK(level BETWEEN 1 AND 50))`

type CreatureState struct {
	Key        uint32
	Satiety    byte
	Experience uint32
	Level      byte
	Name       string
}

// ActiveCreature is the attributes slot, independent of any cosmetic pet.
// A room transition only needs the equipped instance for NOTI102.
func (s *Store) ActiveCreature(ctx context.Context, role int64) (Item, error) {
	var pet CreatureState
	it := Item{Space: 3, Slot: 26}
	err := s.db.QueryRowContext(ctx, `SELECT i.id,i.template,i.durability,p.creature_key,p.satiety,p.experience,p.level,p.name
		FROM items i JOIN item_creature p ON p.item_id=i.id
		WHERE i.character_id=? AND i.space=3 AND i.slot=26`, role).Scan(&it.ID, &it.Template, &it.Durability, &pet.Key, &pet.Satiety, &pet.Experience, &pet.Level, &pet.Name)
	if err == sql.ErrNoRows {
		return Item{}, nil
	}
	if err != nil {
		return Item{}, err
	}
	it.Creature = &pet
	return it, nil
}

// These are the already-hatched templates and artifacts verified
// against scripts-conquest.db. An egg needs a separate hatch operation.
var creatureTemplates = map[uint32]struct{ kind, name string }{
	400991606: {"[creature]", "调律旅行家波诺兹"},
	// 10419342 奥德赛消耗品包裹，直接发放已孵化的宠物。
	100991331: {"[creature]", "奥德赛之引路者"},
	// Character pass boxes 490719591, 490719592 and 490719593.
	400950031: {"[artifact red]", ""},
	400960029: {"[artifact blue]", ""},
	400970036: {"[artifact green]", ""},
	400991307: {"[creature]", "命运之宁芙仙女"},
	400991371: {"[creature]", "阳光向导温蒂妮"},
	400990817: {"[creature]", "太初之赛丽亚"},
	400970050: {"[artifact green]", ""},
	400960049: {"[artifact blue]", ""},
	400950045: {"[artifact red]", ""},
	// 千海天探索笔记 490041700, 490041701, 490041702.
	400950037: {"[artifact red]", ""},
	400950038: {"[artifact red]", ""},
	400950039: {"[artifact red]", ""},
	400950040: {"[artifact red]", ""},
	400950041: {"[artifact red]", ""},
	400950042: {"[artifact red]", ""},
	400960035: {"[artifact blue]", ""},
	400960036: {"[artifact blue]", ""},
	400960037: {"[artifact blue]", ""},
	400960038: {"[artifact blue]", ""},
	400960039: {"[artifact blue]", ""},
	400970044: {"[artifact green]", ""},
	// 490044386. Names are checked against items.db when claiming.
	400991419: {"[creature]", "萌趣像素极诣·剑魂"},
	400991420: {"[creature]", "萌趣像素极诣·鬼泣"},
	400991421: {"[creature]", "萌趣像素极诣·狂战士"},
	400991422: {"[creature]", "萌趣像素极诣·阿修罗"},
	400991423: {"[creature]", "萌趣像素极诣·剑影"},
	400991424: {"[creature]", "萌趣像素极诣·驭剑士"},
	400991425: {"[creature]", "萌趣像素极诣·契魔者"},
	400991426: {"[creature]", "萌趣像素极诣·流浪武士"},
	400991427: {"[creature]", "萌趣像素极诣·暗殿骑士"},
	400991428: {"[creature]", "萌趣像素极诣·刃影"},
	400991429: {"[creature]", "萌趣像素归元·男气功师"},
	400991430: {"[creature]", "萌趣像素归元·男散打"},
	400991431: {"[creature]", "萌趣像素归元·男街霸"},
	400991432: {"[creature]", "萌趣像素归元·男柔道家"},
	400991433: {"[creature]", "萌趣像素归元·女气功师"},
	400991434: {"[creature]", "萌趣像素归元·女散打"},
	400991435: {"[creature]", "萌趣像素归元·女街霸"},
	400991436: {"[creature]", "萌趣像素归元·女柔道家"},
	400991437: {"[creature]", "萌趣像素重霄·男漫游枪手"},
	400991438: {"[creature]", "萌趣像素重霄·男枪炮师"},
	400991439: {"[creature]", "萌趣像素重霄·男机械师"},
	400991440: {"[creature]", "萌趣像素重霄·男弹药专家"},
	400991441: {"[creature]", "萌趣像素重霄·合金战士"},
	400991442: {"[creature]", "萌趣像素重霄·女漫游枪手"},
	400991443: {"[creature]", "萌趣像素重霄·女枪炮师"},
	400991444: {"[creature]", "萌趣像素重霄·女机械师"},
	400991445: {"[creature]", "萌趣像素重霄·女弹药专家"},
	400991446: {"[creature]", "萌趣像素重霄·协战师"},
	400991447: {"[creature]", "萌趣像素知源·元素爆破师"},
	400991448: {"[creature]", "萌趣像素知源·冰结师"},
	400991449: {"[creature]", "萌趣像素知源·猩红法师"},
	400991450: {"[creature]", "萌趣像素知源·逐风者"},
	400991451: {"[creature]", "萌趣像素知源·次元行者"},
	400991452: {"[creature]", "萌趣像素知源·元素师"},
	400991453: {"[creature]", "萌趣像素知源·召唤师"},
	400991454: {"[creature]", "萌趣像素知源·战斗法师"},
	400991455: {"[creature]", "萌趣像素知源·魔道学者"},
	400991456: {"[creature]", "萌趣像素知源·小魔女"},
	400991457: {"[creature]", "萌趣像素光启·男光明骑士"},
	400991458: {"[creature]", "萌趣像素光启·男蓝拳使者"},
	400991459: {"[creature]", "萌趣像素光启·男驱魔师"},
	400991460: {"[creature]", "萌趣像素光启·惩戒者"},
	400991461: {"[creature]", "萌趣像素光启·女光明骑士"},
	400991462: {"[creature]", "萌趣像素光启·正义审判者"},
	400991463: {"[creature]", "萌趣像素光启·女驱魔师"},
	400991464: {"[creature]", "萌趣像素光启·除恶者"},
	400991465: {"[creature]", "萌趣像素隐夜·暗星"},
	400991466: {"[creature]", "萌趣像素隐夜·黑夜术士"},
	400991467: {"[creature]", "萌趣像素隐夜·忍者"},
	400991468: {"[creature]", "萌趣像素隐夜·影舞者"},
	400991469: {"[creature]", "萌趣像素皓曦·精灵骑士"},
	400991470: {"[creature]", "萌趣像素皓曦·混沌魔灵"},
	400991471: {"[creature]", "萌趣像素皓曦·帕拉丁"},
	400991472: {"[creature]", "萌趣像素皓曦·龙骑士"},
	400991473: {"[creature]", "萌趣像素千魂·征战者"},
	400991474: {"[creature]", "萌趣像素千魂·决战者"},
	400991475: {"[creature]", "萌趣像素千魂·狩猎者"},
	400991476: {"[creature]", "萌趣像素千魂·暗枪士"},
	400991477: {"[creature]", "萌趣像素苍暮·暗刃"},
	400991478: {"[creature]", "萌趣像素苍暮·特工"},
	400991479: {"[creature]", "萌趣像素苍暮·战线佣兵"},
	400991480: {"[creature]", "萌趣像素苍暮·源能专家"},
	400991481: {"[creature]", "萌趣像素聆风·缪斯"},
	400991482: {"[creature]", "萌趣像素聆风·旅人"},
	400991483: {"[creature]", "萌趣像素聆风·猎人"},
	400991484: {"[creature]", "萌趣像素聆风·妖护使"},
	400991485: {"[creature]", "萌趣像素聆风·奇美拉"},
	400991486: {"[creature]", "萌趣像素极诣·黑暗武士"},
	400991487: {"[creature]", "萌趣像素知源·缔造者"},
	400991488: {"[creature]", "萌趣像素光启·女蓝拳使者"},
	400991489: {"[creature]", "萌趣像素鸣锋·破浪者"},
}

func IsCreatureKind(kind string) bool {
	switch kind {
	case "[creature]", "[artifact red]", "[artifact blue]", "[artifact green]":
		return true
	}
	return false
}

func SupportedCreature(template uint32, kind string) bool {
	def, ok := creatureTemplates[template]
	return ok && def.kind == kind
}

func creatureRange(kind string) (int, int) {
	if kind == "[creature]" {
		return 0, 319
	}
	return 320, 375
}

// Used by both the GM and the V5 issuer, in the same transaction as their
// idempotency receipts. Item instance IDs never change on slot exchanges.
func grantCreatureTx(ctx context.Context, tx *sql.Tx, role int64, template uint32, kind string, durability uint16, origin string) error {
	if tx == nil || role <= 0 || origin == "" || !SupportedCreature(template, kind) {
		return fmt.Errorf("不支持此宠物或宠物装备 %d", template)
	}
	if _, err := tx.ExecContext(ctx, creatureSchema); err != nil {
		return err
	}
	first, last := creatureRange(kind)
	rows, err := tx.QueryContext(ctx, `SELECT slot FROM items WHERE character_id=? AND space=? AND slot BETWEEN ? AND ? ORDER BY slot`, role, CreatureSpace, first, last)
	if err != nil {
		return err
	}
	slot := first
	for rows.Next() {
		var n int
		if err = rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		if n != slot {
			break
		}
		slot++
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if slot > last {
		if kind == "[creature]" {
			return fmt.Errorf("宠物栏空间不足")
		}
		return fmt.Errorf("宠物装备栏空间不足")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO items(character_id,space,slot,template,durability,origin)
 SELECT id,?,?,?,?,? FROM characters WHERE id=? AND account='local-stage1'`, CreatureSpace, slot, template, durability, origin, role)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("没有找到宠物所属角色 %d", role)
	}
	if kind == "[creature]" {
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO item_creature(item_id,name) VALUES(?,?)", id, creatureTemplates[template].name)
		return err
	}
	return nil
}

// FeedCreature567 consumes one [feed] stack at the carried slot and fills the
// equipped creature's satiety to 100 in a single transaction.
func (s *Store) FeedCreature567(ctx context.Context, role int64, slot uint16, template uint32) (Item, Item, error) {
	var used, pet Item
	if s == nil || role <= 0 || template == 0 {
		return used, pet, fmt.Errorf("缺少宠物饲料")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return used, pet, err
	}
	defer tx.Rollback()
	var qty int64
	if err = tx.QueryRowContext(ctx, `SELECT quantity FROM stackable_items WHERE character_id=? AND slot=? AND template=? AND quantity>0`, role, slot, template).Scan(&qty); err != nil {
		return used, pet, fmt.Errorf("背包中未找到宠物饲料")
	}
	if _, err = tx.ExecContext(ctx, creatureSchema); err != nil {
		return used, pet, err
	}
	var petID int64
	var satiety int
	if err = tx.QueryRowContext(ctx, `SELECT i.id,p.satiety FROM items i JOIN item_creature p ON p.item_id=i.id
		WHERE i.character_id=? AND i.space=3 AND i.slot=26`, role).Scan(&petID, &satiety); err != nil {
		return used, pet, fmt.Errorf("未装备宠物，无法喂食")
	}
	if satiety >= 100 {
		return used, pet, fmt.Errorf("宠物饱食度已满，未消耗饲料")
	}
	if qty == 1 {
		if _, err = tx.ExecContext(ctx, `DELETE FROM stackable_items WHERE character_id=? AND slot=? AND template=?`, role, slot, template); err != nil {
			return used, pet, err
		}
	} else if _, err = tx.ExecContext(ctx, `UPDATE stackable_items SET quantity=quantity-1 WHERE character_id=? AND slot=? AND template=?`, role, slot, template); err != nil {
		return used, pet, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE item_creature SET satiety=100 WHERE item_id=?`, petID); err != nil {
		return used, pet, err
	}
	if err = tx.Commit(); err != nil {
		return used, pet, err
	}
	used = Item{Space: 0, Slot: slot, Template: template, Quantity: uint32(qty - 1)}
	pet, err = s.ActiveCreature(ctx, role)
	return used, pet, err
}
