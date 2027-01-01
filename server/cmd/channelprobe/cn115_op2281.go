package main

func init() { registerCn115Proto(2281, compatOp2281UnownedBattle) }

func compatOp2281UnownedBattle(env compatOpEnv) error {
	env.log("cn115_unowned_battle_request", nil)
	return nil
}
