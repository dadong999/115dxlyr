package main

func init() { registerCn115Proto(2132, compatOp2132UnownedBattle) }

func compatOp2132UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
