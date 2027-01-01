package main

func init() { registerCn115Proto(2352, compatOp2352WorldBossHeartbeat) }

func compatOp2352WorldBossHeartbeat(env compatOpEnv) error {
	env.log("compat_worldboss_heartbeat", nil)
	return nil
}
