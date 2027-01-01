package main

func init() { registerCn115Proto(2010, compatOp2010UnownedBattle) }

func compatOp2010UnownedBattle(env compatOpEnv) error {
	env.log("cn115_unowned_battle_request", nil)
	return nil
}
