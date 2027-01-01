package main

func init() { registerCn115Proto(2368, compatOp2368UnownedBattle) }

func compatOp2368UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
