package main

func init() { registerCn115Proto(240, cn115Op240ExpertUpgrade) }

// C240 专家机器升级:与 C236 共用 cn115ExpertMachine(实现见 cn115_op236.go)。
func cn115Op240ExpertUpgrade(env compatOpEnv) error {
	return cn115ExpertMachine(env, env.cats)
}
