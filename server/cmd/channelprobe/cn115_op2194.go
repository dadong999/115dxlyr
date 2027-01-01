package main

func init() { registerCn115Proto(2194, compatOp2194UnownedBattle) }

func compatOp2194UnownedBattle(env compatOpEnv) error {
	env.log("cn115_unowned_battle_request", nil)
	return nil
}
