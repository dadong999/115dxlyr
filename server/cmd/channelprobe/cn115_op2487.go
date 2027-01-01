package main

func init() { registerCn115Proto(2487, compatOp2487PassClaim) }

// C2487 通行证/战令领取(实现见 pass_event567.go)。
func compatOp2487PassClaim(env compatOpEnv) error {
	return handlePassClaim567(env)
}
