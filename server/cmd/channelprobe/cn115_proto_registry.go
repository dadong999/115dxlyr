package main

import (
	"encoding/binary"
	"fmt"
)

// "一协议一文件"注册表:每个 cn115_opNNN.go 在 init() 里登记自己负责的
// Category-1 操作码,cn115OpsDispatch 负责分发。
// 新增协议只需要新建一个 cn115_opNNN.go,不必再改共享文件。
var cn115ProtoHandlers = map[uint16]func(compatOpEnv) error{}

func registerCn115Proto(op uint16, fn func(compatOpEnv) error) {
	if fn == nil || cn115ProtoHandlers[op] != nil {
		panic(fmt.Sprintf("invalid CN handler %d", op))
	}
	cn115ProtoHandlers[op] = fn
}

// Unowned opcodes must fall through to the regular 56.7.15 dispatch.
func cn115OpsDispatch(env compatOpEnv) (bool, error) {
	if fn := cn115ProtoHandlers[env.op]; fn != nil {
		return true, fn(env)
	}
	return false, nil
}

func cn115Sequence(raw []byte) uint16 {
	if len(raw) < 13 {
		return 0
	}
	return binary.LittleEndian.Uint16(raw[11:13])
}

// Never take over an existing native handler, even if an additional command
// is registered by a future compatibility module.
func cn115TownOperation(op uint16, town uint32, transient bool, channel uint32) bool {
	switch op {
	case 1784, 1785, 1823, 1824:
		return !transient || channel == 69
	case 1908, 1910, 1911, 1912, 1913, 1914, 1915, 1916, 1917, 1922, 1924, 1925, 1926, 1927, 1928:
		return !transient && (town == 38 || dnlIsHomeTown(town))
	case 1983, 1984:
		return !transient
	}
	return false
}
