package main

func init() { registerCn115Proto(2131, compatOp2131UnownedBattle) }

func compatOp2131UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
