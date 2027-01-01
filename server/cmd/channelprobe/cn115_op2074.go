package main

func init() { registerCn115Proto(2074, compatOp2074UnownedBattle) }

func compatOp2074UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
