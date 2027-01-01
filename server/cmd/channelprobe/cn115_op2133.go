package main

func init() { registerCn115Proto(2133, compatOp2133UnownedBattle) }

func compatOp2133UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
