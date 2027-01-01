package main

func init() { registerCn115Proto(2072, compatOp2072UnownedBattle) }

func compatOp2072UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
