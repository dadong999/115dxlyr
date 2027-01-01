package main

func init() { registerCn115Proto(2472, compatOp2472EmberUnowned) }

func compatOp2472EmberUnowned(env compatOpEnv) error {
	env.log("compat_ember_unowned_run", nil)
	return nil
}
