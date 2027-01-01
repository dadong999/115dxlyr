package main

func init() { registerCn115Proto(1635, compatOp1635UnownedBattle) }

func compatOp1635UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
