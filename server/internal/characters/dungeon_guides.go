package characters

import (
	"context"
	"fmt"
)

// 56.7.15 "玩法信息"/副本指引的按角色设置(character_dungeon_setting)。
// 与 C# SqliteDungeonGuideStore 一致:键 0..174,值 u16;键 105 的 bit1 表示
// 隐藏奥库鲁斯指引图。
type DungeonSetting struct {
	Key   uint16
	Value uint16
}

func (s *Store) openDungeonSettings(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS character_dungeon_setting(
character_id INTEGER NOT NULL,
setting_key INTEGER NOT NULL CHECK(setting_key BETWEEN 0 AND 174),
setting_value INTEGER NOT NULL CHECK(setting_value BETWEEN 0 AND 65535),
PRIMARY KEY(character_id,setting_key))`)
	return err
}

func (s *Store) ReadDungeonSettings(ctx context.Context, role int64) ([]DungeonSetting, error) {
	if err := s.openDungeonSettings(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT setting_key,setting_value FROM character_dungeon_setting WHERE character_id=? ORDER BY setting_key`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DungeonSetting
	for rows.Next() {
		var e DungeonSetting
		if err = rows.Scan(&e.Key, &e.Value); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SaveDungeonSettings mirrors C# Save: the character must belong to the local
// account, keys must be unique and within 0..174, and the write is atomic.
func (s *Store) SaveDungeonSettings(ctx context.Context, role int64, entries []DungeonSetting) (bool, error) {
	if len(entries) > 175 {
		return false, nil
	}
	seen := map[uint16]bool{}
	for _, e := range entries {
		if e.Key >= 175 || seen[e.Key] {
			return false, nil
		}
		seen[e.Key] = true
	}
	if err := s.openDungeonSettings(ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM characters WHERE id=? AND account='local-stage1'`, role).Scan(&exists); err != nil {
		return false, err
	}
	if exists != 1 {
		return false, nil
	}
	for _, e := range entries {
		if _, err = tx.ExecContext(ctx, `INSERT INTO character_dungeon_setting(character_id,setting_key,setting_value) VALUES(?,?,?)
ON CONFLICT(character_id,setting_key) DO UPDATE SET setting_value=excluded.setting_value`, role, e.Key, e.Value); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

func (s *Store) SetOculusGuideHidden(ctx context.Context, role int64, hidden bool) (bool, error) {
	if err := s.openDungeonSettings(ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM characters WHERE id=? AND account='local-stage1'`, role).Scan(&exists); err != nil {
		return false, err
	}
	if exists != 1 {
		return false, nil
	}
	value := 0
	if hidden {
		value = 2
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO character_dungeon_setting(character_id,setting_key,setting_value) VALUES(?,105,?)
ON CONFLICT(character_id,setting_key) DO UPDATE SET setting_value=(setting_value & 65533) | ?`, role, value, value); err != nil {
		return false, fmt.Errorf("save oculus image: %w", err)
	}
	return true, tx.Commit()
}

// ReadCharacterOptions 读取角色设置组 18/19/20(C# character_client_option)。
func (s *Store) ReadCharacterOptions(ctx context.Context, role int64) (map[byte][]DungeonSetting, error) {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS character_client_option(
character_id INTEGER NOT NULL,
option_group INTEGER NOT NULL CHECK(option_group BETWEEN 1 AND 255),
option_key INTEGER NOT NULL CHECK(option_key BETWEEN 0 AND 65535),
option_value INTEGER NOT NULL CHECK(option_value BETWEEN 0 AND 65535),
PRIMARY KEY(character_id,option_group,option_key))`); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT option_group,option_key,option_value FROM character_client_option WHERE character_id=? AND option_group IN (18,19,20) ORDER BY option_group,option_key`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[byte][]DungeonSetting{}
	for rows.Next() {
		var group int
		var e DungeonSetting
		if err = rows.Scan(&group, &e.Key, &e.Value); err != nil {
			return nil, err
		}
		out[byte(group)] = append(out[byte(group)], e)
	}
	return out, rows.Err()
}

// SaveCharacterOptions 保存 C2S 2377 scope=0 group 18/19/20;不发送应答(与 C# 一致)。
func (s *Store) SaveCharacterOptions(ctx context.Context, role int64, group byte, entries []DungeonSetting) (bool, error) {
	var capacity int
	switch group {
	case 18:
		capacity = 6
	case 19, 20:
		capacity = 128
	default:
		return false, nil
	}
	if len(entries) == 0 || len(entries) > capacity {
		return false, nil
	}
	seen := map[uint16]bool{}
	for _, e := range entries {
		if int(e.Key) >= capacity || seen[e.Key] {
			return false, nil
		}
		seen[e.Key] = true
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS character_client_option(
character_id INTEGER NOT NULL,
option_group INTEGER NOT NULL CHECK(option_group BETWEEN 1 AND 255),
option_key INTEGER NOT NULL CHECK(option_key BETWEEN 0 AND 65535),
option_value INTEGER NOT NULL CHECK(option_value BETWEEN 0 AND 65535),
PRIMARY KEY(character_id,option_group,option_key))`); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM characters WHERE id=? AND account='local-stage1'`, role).Scan(&exists); err != nil {
		return false, err
	}
	if exists != 1 {
		return false, nil
	}
	for _, e := range entries {
		if _, err = tx.ExecContext(ctx, `INSERT INTO character_client_option(character_id,option_group,option_key,option_value) VALUES(?,?,?,?)
ON CONFLICT(character_id,option_group,option_key) DO UPDATE SET option_value=excluded.option_value`, role, group, e.Key, e.Value); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}
