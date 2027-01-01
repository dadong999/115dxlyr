package main

import (
	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1912, dnlStorageUpgrade) }

// dnlStorageUpgrade mirrors Cn115DnlStorageUpgradeHandler (C1912)。
//
// C# 的 ReadStorageLevel 恒返回 MaterialBagFlag(8 级 = 240 格),因此升级分支
// (curB1 < 8)实际不可达,总是回 [0] 表示已满级;保留 RowCaps/RowCosts 表以便
// 日后放开逐级升级时直接对齐客户端 storage.cos。
func dnlStorageUpgrade(env compatOpEnv) error {
	if !dnlReady(env) {
		return nil
	}
	const maxLevel = 8 // len(RowCaps) = len(RowCosts)
	cur := gamewire.DnlMaterialBagFlag
	if cur < 1 || cur >= maxLevel {
		env.log("dnl_storage_max", map[string]any{"level": cur})
		return env.send(1, 1912, []byte{0})
	}
	// 不可达分支(保留以对齐 C# 结构)。
	return env.send(1, 1912, []byte{0})
}
