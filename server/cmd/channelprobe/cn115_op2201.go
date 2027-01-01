package main

func init() { registerCn115Proto(2201, compatOp2201ScriptoriumIdle) }

func compatOp2201ScriptoriumIdle(env compatOpEnv) error {
	env.log("compat_scriptorium_idle", nil)
	return nil
}
