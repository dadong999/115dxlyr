package main

func init() { registerCn115Proto(1016, cn115Op1016CollectBoxAdd) }

func cn115Op1016CollectBoxAdd(env compatOpEnv) error {
	boxIndex, box, account, ok := cn115CollectBoxTarget(env, env.cats)
	if !ok {
		return nil
	}
	return cn115CollectBoxAdd(env, env.cats, account, boxIndex, box)
}
