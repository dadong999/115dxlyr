package main

import (
	"encoding/binary"
	"time"
)

func init() { registerCn115Proto(1018, compatOp1018CollectBox) }

func compatOp1018CollectBox(env compatOpEnv) error {
	if env.cats.collectBox != nil {
		return cn115Op1018CollectBoxExtend(env)
	}
	return compatCollectBox(env)
}

// cn115Op1018CollectBoxExtend mirrors Cn115CollectBoxHandler C1018(延长到期):
// 基线到期时间已是 2037 年,只重推所有盒子状态。
func cn115Op1018CollectBoxExtend(env compatOpEnv) error {
	boxIndex, _, account, ok := cn115CollectBoxTarget(env, env.cats)
	if !ok {
		return nil
	}
	env.log("cn115_collect_box_extend_noop", map[string]any{"box": boxIndex})
	return cn115CollectBoxStates(env, env.cats, account, boxIndex)
}

func compatCollectBox(env compatOpEnv) error {
	box := byte(0)
	if len(env.plain) > 0 {
		box = env.plain[0]
	}
	body := make([]byte, 8)
	body[0] = box
	body[1] = 0
	// Base expiry already far in the future: remaining seconds until 2037.
	const expiry2037 = 2114380800 // 2037-01-01T00:00:00Z
	if rem := int64(expiry2037) - time.Now().Unix(); rem > 0 {
		binary.LittleEndian.PutUint32(body[2:], uint32(rem))
	}
	env.log("compat_collect_box_extend_noop", map[string]any{"box": box})
	return env.send(0, 1018, body)
}
