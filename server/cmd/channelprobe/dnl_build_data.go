package main

// 家园建造消耗表,对照 C# Cn115DnlBuildActionHandler:
//   dnlUpgradeCosts  — building.cos 各级升级消耗(键=目标等级:印章 + 材料列表)
//   dnlDecorationBuildCosts — 装饰物件 objectIndex(1..91) 的建造道具 itemId

type dnlUpgradeCost struct {
	Seal uint32
	Mats []dnlMatCost
}

type dnlMatCost struct {
	Item uint32
	Cnt  uint32
}

var dnlUpgradeCosts = map[string]map[uint32]dnlUpgradeCost{
	"landmark": {
		2:  {Seal: 0, Mats: []dnlMatCost{}},
		3:  {Seal: 60, Mats: []dnlMatCost{{10332523, 3}}},
		4:  {Seal: 90, Mats: []dnlMatCost{{10332523, 4}}},
		5:  {Seal: 150, Mats: []dnlMatCost{{10332523, 5}, {10333149, 1}}},
		6:  {Seal: 300, Mats: []dnlMatCost{{10332523, 7}, {10333149, 5}}},
		7:  {Seal: 500, Mats: []dnlMatCost{{10332523, 10}, {10333149, 10}}},
		8:  {Seal: 800, Mats: []dnlMatCost{{10332523, 12}, {10333149, 13}}},
		9:  {Seal: 1200, Mats: []dnlMatCost{{10332523, 15}, {10333149, 17}}},
		10: {Seal: 1600, Mats: []dnlMatCost{{10332523, 25}, {10333149, 20}}},
		11: {Seal: 2000, Mats: []dnlMatCost{{10332523, 30}, {10333149, 25}}},
		12: {Seal: 2400, Mats: []dnlMatCost{{10332523, 40}, {10333149, 35}}},
		13: {Seal: 2800, Mats: []dnlMatCost{{10332523, 60}, {10333149, 45}}},
		14: {Seal: 3200, Mats: []dnlMatCost{{10332523, 80}, {10333149, 60}}},
		15: {Seal: 3600, Mats: []dnlMatCost{{10332523, 105}, {10333149, 80}}},
		16: {Seal: 4000, Mats: []dnlMatCost{{10332523, 140}, {10333149, 105}}},
		17: {Seal: 4400, Mats: []dnlMatCost{{10332523, 180}, {10333149, 135}}},
		18: {Seal: 4800, Mats: []dnlMatCost{{10332523, 240}, {10333149, 175}}},
		19: {Seal: 5200, Mats: []dnlMatCost{{10332523, 360}, {10333149, 230}}},
		20: {Seal: 5600, Mats: []dnlMatCost{{10332523, 490}, {10333149, 300}}},
	},
	"farm": {
		2: {Seal: 200, Mats: []dnlMatCost{{10332584, 50}, {10332585, 50}}},
		3: {Seal: 400, Mats: []dnlMatCost{{10332590, 75}, {10332591, 75}}},
		4: {Seal: 800, Mats: []dnlMatCost{{10332586, 100}, {10332588, 100}}},
	},
	"item manufacturer": {
		2: {Seal: 200, Mats: []dnlMatCost{{10332526, 50}, {10332527, 50}}},
		3: {Seal: 400, Mats: []dnlMatCost{{10332529, 70}, {10332537, 80}}},
		4: {Seal: 800, Mats: []dnlMatCost{{10332536, 100}, {10332535, 120}}},
	},
	"fishing": {
		2: {Seal: 230, Mats: []dnlMatCost{{10332595, 15}, {10332596, 10}}},
		3: {Seal: 410, Mats: []dnlMatCost{{10332596, 20}, {10332598, 15}}},
		4: {Seal: 860, Mats: []dnlMatCost{{10332598, 25}, {10332600, 20}}},
	},
	"archive": {
		2: {Seal: 100, Mats: []dnlMatCost{{10332566, 30}, {10332567, 30}}},
		3: {Seal: 200, Mats: []dnlMatCost{{10332569, 50}, {10332549, 45}}},
		4: {Seal: 400, Mats: []dnlMatCost{{10332568, 80}, {10332550, 100}}},
	},
}

var dnlDecorationBuildCosts = map[uint32]uint32{
	1: 10333323, 2: 10333322, 3: 10333340, 4: 10333321, 5: 10333343, 6: 10333342,
	7: 10333316, 8: 10333317, 9: 10333320, 10: 10333314, 11: 10333332, 12: 10333333,
	13: 10333334, 14: 10333335, 15: 10333339, 16: 10333357, 17: 10333341, 18: 10333356,
	19: 10333325, 20: 10333318, 21: 10333319, 22: 10333324, 23: 10333326, 24: 10333336,
	25: 10333350, 26: 10333337, 27: 10333351, 28: 10333352, 29: 10333338, 30: 10333329,
	31: 10333328, 32: 10333354, 33: 10333355, 34: 10333315, 35: 10332732, 36: 10333330,
	37: 10333345, 38: 10333344, 39: 10333327, 40: 10333331, 41: 10332695, 42: 10332696,
	43: 10332697, 44: 10332698, 45: 10332699, 46: 10332700, 47: 10332701, 48: 10332702,
	49: 10332703, 50: 10332704, 51: 10332705, 52: 10332706, 53: 10332707, 54: 10332708,
	55: 10332709, 56: 10332710, 57: 10332711, 58: 10332712, 59: 10332713, 60: 10332714,
	61: 10332715, 62: 10332716, 63: 10332717, 64: 10332718, 65: 10332719, 66: 10332720,
	67: 10332721, 68: 10332722, 69: 10332723, 70: 10332724, 71: 10332725, 72: 10332726,
	73: 10332727, 74: 10332728, 75: 10332729, 76: 10332730, 77: 10332731, 78: 10332733,
	79: 10332734, 80: 10332735, 81: 10332736, 82: 10332737, 83: 10332738, 84: 10332739,
	85: 10332740, 86: 10332741, 87: 10332742, 88: 10332743, 89: 10332744, 90: 10332745,
	91: 10332746,
}

// dnlBuildCosType 把协议 building typeID 映射为 building.cos 的 type 名。
// 1=fishing / 2=farm / 3=item manufacturer / 4=archive / 5=landmark(泉水) / 6,7,8=三栋初始小屋。
var dnlBuildCosType = map[uint32]string{
	5: "landmark",
	1: "fishing",
	2: "farm",
	3: "item manufacturer",
	4: "archive",
}

// dnlBuildAck 组装 S1922 ACK: status=1 + 请求体回显(C# 的 u8 status + body)。
func dnlBuildAck(status byte, body []byte) []byte {
	out := make([]byte, 1+len(body))
	out[0] = status
	copy(out[1:], body)
	return out
}
