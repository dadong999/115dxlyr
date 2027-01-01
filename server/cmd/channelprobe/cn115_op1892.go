package main

import (
	"context"
	"encoding/binary"

	"dnflocal/internal/gamewire"
)

func init() { registerCn115Proto(1892, compatWeiyangFunding) }

func compatWeiyangFunding(env compatOpEnv) error {
	value, err := gamewire.ParseWeiyangFunding(env.plain)
	if err != nil || env.role == nil {
		return env.send(1, 1892, gamewire.WeiyangFundingResultPadded(false, 1))
	}
	if value < 0 {
		return env.send(1, 1892, gamewire.WeiyangFundingResultPadded(false, 0x5f))
	}
	gold, gerr := env.store.Gold(context.Background(), env.roleID())
	if gerr != nil || uint32(value) > gold {
		return env.send(1, 1892, gamewire.WeiyangFundingResultPadded(false, 0x5f))
	}
	v := make([]byte, 4)
	binary.LittleEndian.PutUint32(v, uint32(value))
	if err := env.store.CompatWrite(context.Background(), env.roleID(), "weiyang.funding", v); err != nil {
		env.log("compat_weiyang_funding_error", map[string]any{"error": err.Error()})
		return env.send(1, 1892, gamewire.WeiyangFundingResultPadded(false, 1))
	}
	env.log("compat_weiyang_funding_saved", map[string]any{"value": value})
	return env.send(1, 1892, gamewire.WeiyangFundingResultPadded(true, 0))
}
