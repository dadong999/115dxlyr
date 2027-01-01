package main

func init() { registerCn115Proto(2069, compatOp2069UnownedBattle) }

func compatOp2069UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
