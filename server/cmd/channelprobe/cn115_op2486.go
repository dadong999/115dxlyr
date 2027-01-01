package main

func init() { registerCn115Proto(2486, compatOp2486PassClaim) }

// C2486 通行证/战令领取(实现见 pass_event567.go)。
func compatOp2486PassClaim(env compatOpEnv) error {
	return handlePassClaim567(env)
}
