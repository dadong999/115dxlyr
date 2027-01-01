package main

func init() { registerCn115Proto(2116, compatOp2116UnownedBattle) }

func compatOp2116UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
