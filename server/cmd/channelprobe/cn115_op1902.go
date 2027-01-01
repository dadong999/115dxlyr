package main

func init() { registerCn115Proto(1902, compatOp1902UnownedBattle) }

func compatOp1902UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
