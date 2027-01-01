package main

func init() { registerCn115Proto(2192, compatOp2192UnownedBattle) }

func compatOp2192UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
