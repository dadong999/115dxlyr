package main

func init() { registerCn115Proto(1722, compatOp1722EquipmentInheritance) }

// C1722 equipment inheritance mirrors Cn115EquipmentInheritanceHandler (implementation in feature_ops567.go).
func compatOp1722EquipmentInheritance(env compatOpEnv) error {
	return handleEquipmentInheritance567(env)
}
