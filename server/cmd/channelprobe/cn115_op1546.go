package main

func init() { registerCn115Proto(1546, compatOp1546UnownedBattle) }

func compatOp1546UnownedBattle(env compatOpEnv) error {
	env.log("cn115_unowned_battle_request", nil)
	return nil
}
