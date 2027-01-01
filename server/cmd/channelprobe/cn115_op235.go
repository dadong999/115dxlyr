package main

import "encoding/binary"

func init() { registerCn115Proto(235, cn115Op235ExpertDisjoint) }

// cn115DisjointFailure 是 DisjointCn115.Failure(): 16 字节 [0,19,0,...]。
func cn115DisjointFailure() []byte {
	body := make([]byte, 16)
	body[1] = 19
	return body
}

// cn115Op235ExpertDisjoint mirrors Cn110ExpertDisjointHandler (C235 个人分解机分解):
//
//	frame>=21B 且 (len-13)%8==0; body 明文: u16 owner(@0), u8 space(@2, 0 或 47),
//	u8 n(@3, 非 0), u16 slots(@4+2i, 不可重复), 总长 = ((n*2+11)/8)*8。
//	任何失败回 DisjointCn115.Failure()(16 字节 [0,19,0,...])。
//
// Go 未接分解机职业/耐久(ExpertJobs),校验请求后按 C# 失败分支回 Failure。
func cn115Op235ExpertDisjoint(env compatOpEnv) error {
	if env.role == nil || len(env.raw) < 21 {
		return nil
	}
	if (len(env.raw)-13)%8 != 0 {
		env.log("cn115_expert_disjoint_rejected", map[string]any{"reason": "bad_cipher_len", "len": len(env.raw)})
		return env.send(1, 235, cn115DisjointFailure())
	}
	body := env.plain
	valid := len(body) >= 8 && body[3] != 0 && len(body) == ((int(body[3])*2+11)/8)*8
	if valid {
		seen := map[uint16]bool{}
		for i := 0; i < int(body[3]); i++ {
			slot := binary.LittleEndian.Uint16(body[4+2*i : 6+2*i])
			if seen[slot] {
				valid = false
				break
			}
			seen[slot] = true
		}
	}
	env.log("cn115_expert_disjoint_unavailable", map[string]any{"valid": valid, "len": len(body)})
	return env.send(1, 235, cn115DisjointFailure())
}
