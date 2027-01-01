package main

func init() { registerCn115Proto(2009, compatOp2009UnownedBattle) }

func compatOp2009UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
