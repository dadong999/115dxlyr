package main

func init() { registerCn115Proto(706, cn115Op706SortUnlock) }

// C706 解锁槽位:与 C705 共用 cn115SortLock(实现见 cn115_op705.go)。
func cn115Op706SortUnlock(env compatOpEnv) error {
	return cn115SortLock(env)
}
