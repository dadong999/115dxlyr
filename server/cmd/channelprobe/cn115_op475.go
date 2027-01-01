package main

import (
	"context"
)

func init() { registerCn115Proto(475, cn115TutorialConfirm) }

// cn115TutorialConfirm mirrors Cn115TutorialConfirmHandler (C475). C475 carries
// no payload and has no reply: it only persists a tutorial clear that this
// server already established, so the Go side records the confirmation and stays
// silent.
func cn115TutorialConfirm(env compatOpEnv) error {
	if len(env.raw) != 13 || env.role == nil || env.store == nil {
		return nil
	}
	if err := env.store.CompatWrite(context.Background(), env.roleID(), "tutorial.confirm", []byte{1}); err != nil {
		env.log("cn115_tutorial_confirm_error", map[string]any{"error": err.Error()})
		return nil
	}
	env.log("cn115_tutorial_confirm", nil)
	return nil
}
