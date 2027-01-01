package main

func init() { registerCn115Proto(2300, compatOp2300BoostCapsule) }

func compatOp2300BoostCapsule(env compatOpEnv) error {
	env.log("compat_boost_capsule_denied", nil)
	b := make([]byte, 16)
	return env.send(1, env.op, b)
}
