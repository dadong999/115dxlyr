package main

func init() { registerCn115Proto(2193, compatOp2193UnownedBattle) }

func compatOp2193UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
