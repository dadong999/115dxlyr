package main

func init() { registerCn115Proto(1562, compatOp1562UnownedBattle) }

func compatOp1562UnownedBattle(env compatOpEnv) error {
	env.log("cn115_unowned_battle_request", nil)
	return nil
}
