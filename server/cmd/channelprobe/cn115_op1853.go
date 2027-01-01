package main

func init() { registerCn115Proto(1853, compatOp1853UnownedBattle) }

func compatOp1853UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
