package main

func init() { registerCn115Proto(283, compatOp283UnownedBattle) }

func compatOp283UnownedBattle(env compatOpEnv) error {
	env.log("cn115_unowned_battle_request", nil)
	return nil
}
