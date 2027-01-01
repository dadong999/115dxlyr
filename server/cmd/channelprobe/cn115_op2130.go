package main

func init() { registerCn115Proto(2130, compatOp2130UnownedBattle) }

func compatOp2130UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
