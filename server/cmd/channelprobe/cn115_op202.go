package main

func init() { registerCn115Proto(202, cn115Op202AvatarDisjoint) }

// cn115Op202AvatarDisjoint mirrors Cn115AvatarDisjointHandler (C202 装扮分解).
// The request parser, validation, reward rolls and transaction live in
// feature_ops567.go; this wrapper keeps the one-opcode-one-file registry.
func cn115Op202AvatarDisjoint(env compatOpEnv) error {
	return handleAvatarDisjoint567(env)
}
