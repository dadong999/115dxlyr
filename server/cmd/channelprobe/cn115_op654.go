package main

func init() { registerCn115Proto(654, compatOp654UnownedBattle) }

func compatOp654UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
