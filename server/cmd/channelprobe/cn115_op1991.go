package main

func init() { registerCn115Proto(1991, compatOp1991UnownedBattle) }

func compatOp1991UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
