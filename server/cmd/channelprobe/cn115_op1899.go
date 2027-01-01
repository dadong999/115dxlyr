package main

func init() { registerCn115Proto(1899, compatOp1899UnownedBattle) }

func compatOp1899UnownedBattle(env compatOpEnv) error {
	env.log("cn115_unowned_battle_request", nil)
	return nil
}
