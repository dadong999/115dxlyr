package main

import (
	"context"

	"dnflocal/internal/characters"
)

func init() { registerCn115Proto(236, cn115Op236ExpertRepair) }

func cn115Op236ExpertRepair(env compatOpEnv) error {
	return cn115ExpertMachine(env, env.cats)
}

// cn115ExpertMachine mirrors Cn110ExpertMachineHandler.HandleAsync. C# demands
// an empty request (frame.Length == 13) and a closed machine in town, quotes
// the maintenance and answers Success or Failure(19). Insufficient gold is the
// one case that switches the failure code to 22.
func cn115ExpertMachine(env compatOpEnv, cats cn115Catalogs) error {
	if env.op != 236 && env.op != 240 {
		return nil
	}
	if len(env.raw) < 13 || env.role == nil || env.store == nil || cats.expertMachine == nil {
		return nil
	}
	ctx := context.Background()
	failureCode := uint16(19)
	var response []byte
	committed := false

	if len(env.raw) != 13 || !env.town() {
		env.log("cn115_expert_machine_rejected", map[string]any{"bytes": len(env.raw)})
		response = cn115ExpertMachineFailure(failureCode)
	} else {
		before, err := env.store.ExpertMachine(ctx, env.roleID())
		if err == nil {
			var cost uint32
			var after characters.ExpertMachineState
			var quoteErr error
			if env.op == 236 {
				cost, after.Endurance, quoteErr = cats.expertMachine.Repair(before.MachineLevel, before.Endurance)
				after.Job, after.MachineLevel, after.Experience = before.Job, before.MachineLevel, before.Experience
			} else {
				jobLevel := cats.expertMachine.Level(before.Experience, env.role.Level)
				cost, after.MachineLevel, after.Endurance, quoteErr =
					cats.expertMachine.Upgrade(before.MachineLevel, before.Endurance, jobLevel)
				after.Job, after.Experience = before.Job, before.Experience
			}
			if quoteErr != nil {
				env.log("cn115_expert_machine_rejected", map[string]any{"error": quoteErr.Error()})
				response = cn115ExpertMachineFailure(failureCode)
			} else {
				gold, goldErr := env.store.Gold(ctx, env.roleID())
				if goldErr != nil || gold < cost {
					failureCode = 22
					env.log("cn115_expert_machine_gold", map[string]any{"gold": gold, "cost": cost})
					response = cn115ExpertMachineFailure(failureCode)
				} else {
					balance, saveErr := env.store.SaveExpertMachine(ctx, env.roleID(), cost, after)
					if saveErr != nil {
						env.log("cn115_expert_machine_commit_error", map[string]any{"error": saveErr.Error()})
						response = cn115ExpertMachineFailure(failureCode)
					} else {
						response = cn115ExpertMachineSuccess(env.op, balance, after)
						committed = true
						env.log("cn115_expert_machine", map[string]any{
							"cost": cost, "level": after.MachineLevel, "endurance": after.Endurance})
					}
				}
			}
		} else {
			env.log("cn115_expert_machine_rejected", map[string]any{"error": err.Error()})
			response = cn115ExpertMachineFailure(failureCode)
		}
	}

	if err := env.send(1, env.op, cn115Pad8(response)); err != nil {
		return err
	}
	if !committed {
		return nil
	}
	if err := cn115PushBags(env); err != nil {
		return err
	}
	return cn115ExpertMachineState(env)
}
