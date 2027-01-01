package main

import (
	"encoding/binary"
)

func init() { registerCn115Proto(2381, compatOp2381PrimerTransform) }

func compatPrimerFailure() []byte {
	// PrimerTransformCn115.Result(success:false, error:1, request:null, opaque:0)
	b := make([]byte, 16)
	binary.LittleEndian.PutUint16(b[1:], 1)
	return b
}

func compatOp2381PrimerTransform(env compatOpEnv) error {
	env.log("compat_primer_transform_unavailable", nil)
	return env.send(1, env.op, compatPrimerFailure())
}
