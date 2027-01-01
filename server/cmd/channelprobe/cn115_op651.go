package main

func init() { registerCn115Proto(651, compatOp651UnownedBattle) }

func compatOp651UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
