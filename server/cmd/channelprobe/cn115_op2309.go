package main

func init() { registerCn115Proto(2309, compatOp2309UnownedBattle) }

func compatOp2309UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
