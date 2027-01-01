package main

func init() { registerCn115Proto(2471, compatOp2471EmberUnowned) }

func compatOp2471EmberUnowned(env compatOpEnv) error {
	env.log("compat_ember_unowned_run", nil)
	return nil
}
