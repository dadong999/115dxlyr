package main

func init() { registerCn115Proto(2146, compatOp2146UnownedBattle) }

func compatOp2146UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
