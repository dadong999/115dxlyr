package main

func init() { registerCn115Proto(2259, compatOp2259EquipmentAwakening) }

// C2259 equipment awakening (implementation in equipment_awakening.go).
func compatOp2259EquipmentAwakening(env compatOpEnv) error {
	return equipmentAwakeningCN(env)
}
