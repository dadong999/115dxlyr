package gamewire

// 56.7.15 客户端的两条固定确认应答(对照 C# Cn115LoginAck1499Handler /
// Cn115InteractAck2251Handler,实测 1.1.0 抓包):
//
//	C1499 01 00 01 00 ... -> S1499 01 + 回显 u16 + 5 个 0(8 字节)
//	C2251 u32 id        -> S2251 01 + u32 id + 01 + 00 00(8 字节)
func LoginAck1499(body []byte) ([]byte, bool) {
	if len(body) < 2 {
		return nil, false
	}
	reply := make([]byte, 8)
	reply[0] = 1
	copy(reply[1:3], body[:2])
	return reply, true
}

func InteractAck2251(body []byte) ([]byte, bool) {
	if len(body) < 4 {
		return nil, false
	}
	reply := make([]byte, 8)
	reply[0] = 1
	copy(reply[1:5], body[:4])
	reply[5] = 1
	return reply, true
}
