package main

func init() { registerCn115Proto(2408, compatOp2408EmblemDisjoint) }

// C2408 emblem disjoint (implementation in feature_ops567.go).
func compatOp2408EmblemDisjoint(env compatOpEnv) error {
	return handleEmblemDisjoint567(env)
}
