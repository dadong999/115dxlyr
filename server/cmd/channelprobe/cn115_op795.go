package main

func init() { registerCn115Proto(795, compatOp795AvatarRecast) }

// C795 avatar recast mirrors Cn115AvatarRecastHandler (implementation in feature_ops567.go).
func compatOp795AvatarRecast(env compatOpEnv) error {
	return handleAvatarRecast567(env)
}
