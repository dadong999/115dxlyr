package main

func init() { registerCn115Proto(2304, compatOp2304UnownedBattle) }

func compatOp2304UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
