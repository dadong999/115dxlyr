package main

func init() { registerCn115Proto(1854, compatOp1854UnownedBattle) }

func compatOp1854UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
