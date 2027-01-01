package main

func init() { registerCn115Proto(2409, compatOp2409EmblemUpgrade) }

// C2409 emblem upgrade (implementation in feature_ops567.go).
func compatOp2409EmblemUpgrade(env compatOpEnv) error {
	return handleEmblemUpgrade567(env)
}
