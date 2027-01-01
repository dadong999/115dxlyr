package main

func init() { registerCn115Proto(1811, compatOp1811BoostApc) }

func compatOp1811BoostApc(env compatOpEnv) error {
	env.log("compat_boost_apc_accepted_noop", nil)
	return env.send(1, env.op, []byte{1, 0, 0, 0, 0, 0, 0, 0})
}
