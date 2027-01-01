package main

func init() { registerCn115Proto(2346, compatOp2346UnownedBattle) }

func compatOp2346UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
