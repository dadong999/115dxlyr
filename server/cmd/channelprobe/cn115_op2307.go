package main

func init() { registerCn115Proto(2307, compatOp2307UnownedBattle) }

func compatOp2307UnownedBattle(env compatOpEnv) error {
	env.log("compat_unowned_battle_request", nil)
	return nil
}
