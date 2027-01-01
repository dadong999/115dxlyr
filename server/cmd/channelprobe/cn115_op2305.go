package main

func init() { registerCn115Proto(2305, compatOp2305UnownedBattle) }

func compatOp2305UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
