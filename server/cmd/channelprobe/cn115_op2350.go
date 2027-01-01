package main

func init() { registerCn115Proto(2350, compatOp2350WorldBossUnowned) }

func compatOp2350WorldBossUnowned(env compatOpEnv) error {
	env.log("compat_worldboss_unowned_run", nil)
	return nil
}
