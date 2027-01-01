package main

func init() { registerCn115Proto(1017, cn115Op1017CollectBoxRemove) }

func cn115Op1017CollectBoxRemove(env compatOpEnv) error {
	boxIndex, _, account, ok := cn115CollectBoxTarget(env, env.cats)
	if !ok {
		return nil
	}
	return cn115CollectBoxRemove(env, env.cats, account, boxIndex)
}
