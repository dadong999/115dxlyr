package main

func init() { registerCn115Proto(2289, cn115SoleEquipmentOp(2289)) }

// cn115SoleEquipmentOp mirrors Cn115SoleEquipmentHandler for C2289(秘宝品级)、
// C2290(秘宝生成)、C2475(誓约片羽属性变更):
//
//	frame>=13B;成功体为对应当前装备行的结果,失败统一回
//	SoleEquipmentCn115.Result(success=false, 0) = 8 个零字节(C2475 还要求城镇)。
//
// Go 未接秘宝装备服务(Cn115SoleEquipment),校验后按 C# 失败分支回 8 个零字节。
func cn115SoleEquipmentOp(op uint16) func(compatOpEnv) error {
	return func(env compatOpEnv) error {
		if env.role == nil || len(env.raw) < 13 {
			return nil
		}
		reason := "no_sole_equipment_service"
		if op == 2475 && !env.town() {
			reason = "not_town"
		}
		env.log("cn115_sole_equipment_unavailable", map[string]any{"op": op, "reason": reason, "len": len(env.plain)})
		return env.send(1, op, make([]byte, 8))
	}
}
