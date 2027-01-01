package main

import (
	"encoding/binary"
	"fmt"
)

func init() { registerCn115Proto(2, cn115Op2SetUDP) }

// cn115Op2SetUDP mirrors Cn115SetUdpEndpointHandler (C2 SET_UDP_IP_PORT):
//
//	body(>=15B): u8 natType, 4B 公网 IP, 4B 内网 IP, u16 BE 端口, u32 LE MTU
//
// C# 只把端点记到连接状态并打日志;随后回 cat1 C2 的 16 字节 ACK [1,0...]。
// Go 没有 NAT 穿透中继,记录事件后按同形状回 ACK。
func cn115Op2SetUDP(env compatOpEnv) error {
	if len(env.raw) < 13 {
		return nil
	}
	fields := map[string]any{"len": len(env.plain)}
	plain := env.plain
	if len(plain) >= 15 {
		fields["nat"] = plain[0]
		fields["public_ip"] = fmt.Sprintf("%d.%d.%d.%d", plain[1], plain[2], plain[3], plain[4])
		fields["local_ip"] = fmt.Sprintf("%d.%d.%d.%d", plain[5], plain[6], plain[7], plain[8])
		fields["port"] = binary.BigEndian.Uint16(plain[9:11])
		fields["mtu"] = binary.LittleEndian.Uint32(plain[11:15])
	}
	env.log("cn115_party_udp_endpoint", fields)
	ack := make([]byte, 16)
	ack[0] = 1
	return env.send(1, 2, ack)
}
