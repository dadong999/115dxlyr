package main

func init() { registerCn115Proto(2200, compatOp2200ScriptoriumIdle) }

func compatOp2200ScriptoriumIdle(env compatOpEnv) error {
	env.log("compat_scriptorium_idle", nil)
	return nil
}
