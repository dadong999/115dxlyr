package main

func init() { registerCn115Proto(2415, compatOp2415CommunityInit) }

func compatOp2415CommunityInit(env compatOpEnv) error {
	env.log("compat_community_init", nil)
	return env.send(1, 2415, []byte{1})
}
