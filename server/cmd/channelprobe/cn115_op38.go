package main

func init() { registerCn115Proto(38, compatOp38UnownedBattle) }

func compatOp38UnownedBattle(env compatOpEnv) error {
	env.log("cn115_unowned_battle_request", nil)
	return nil
}
