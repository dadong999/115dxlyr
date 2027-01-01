package main

// cn115NewOps 保留供覆盖测试遍历;实际的每个操作码都已按"一协议一文件"
// 注册在 cn115_opNNN.go 的 init() 中,由 cn115ProtoDispatch 统一分发。
var cn115NewOps = []uint16{
	10, 11, 38, 254, 283, 475, 705, 706, 814,
	1546, 1562, 1899, 1901, 2010, 2194, 2281, 2496,
	236, 240, 972, 1015, 1016, 1017,
	1908, 1910, 1911, 1912, 1913, 1914, 1915, 1916, 1917, 1922, 1924, 1925, 1926, 1927, 1928,
	1784, 1785, 1823, 1824,
	2393, 2394, 2395, 2396, 2397, 2398, 2399, 2400,
}

// cn115OpsDispatch reports handled=true for every opcode it owns.
func cn115OpsDispatch(env compatOpEnv) (bool, error) {
	return cn115ProtoDispatch(env)
}
