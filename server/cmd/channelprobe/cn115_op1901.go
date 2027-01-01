package main

func init() { registerCn115Proto(1901, compatOp1901UnownedBattle) }

func compatOp1901UnownedBattle(env compatOpEnv) error {
	env.log("cn115_unowned_battle_request", nil)
	return nil
}
