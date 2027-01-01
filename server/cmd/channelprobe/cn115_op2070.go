package main

func init() { registerCn115Proto(2070, compatOp2070UnownedBattle) }

func compatOp2070UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
