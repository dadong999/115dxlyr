package main

func init() { registerCn115Proto(2334, compatOp2334BoostApc) }

func compatOp2334BoostApc(env compatOpEnv) error {
	env.log("compat_boost_apc_accepted_noop", nil)
	return env.send(1, env.op, []byte{1, 0, 0, 0, 0, 0, 0, 0})
}
