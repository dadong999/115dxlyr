package main

func init() { registerCn115Proto(2147, compatOp2147UnownedBattle) }

func compatOp2147UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
