package main

func init() { registerCn115Proto(2351, compatOp2351WorldBossUnowned) }

func compatOp2351WorldBossUnowned(env compatOpEnv) error {
	env.log("compat_worldboss_unowned_run", nil)
	return nil
}
