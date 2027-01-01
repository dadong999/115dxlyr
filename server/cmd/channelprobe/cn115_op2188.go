package main

func init() { registerCn115Proto(2188, compatOp2188UnownedBattle) }

func compatOp2188UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
