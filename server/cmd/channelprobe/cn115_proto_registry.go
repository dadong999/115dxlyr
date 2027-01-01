package main

import "fmt"

// "一协议一文件"注册表:每个 cn115_opNNN.go 在 init() 里登记自己负责的
// Category-1 操作码,cn115OpsDispatch 末尾统一交给 cn115ProtoDispatch。
// 新增协议只需要新建一个 cn115_opNNN.go,不必再改共享文件。
var cn115ProtoHandlers = map[uint16]func(compatOpEnv) error{}

// cn115ProtoMaybeHandlers 用于需要根据请求内容决定是否认领的操作码:
// 返回 handled=false 表示交回后面的流程继续处理(例如 2285 普通征讨流程)。
var cn115ProtoMaybeHandlers = map[uint16]func(compatOpEnv) (bool, error){}

func registerCn115Proto(op uint16, fn func(compatOpEnv) error) {
	if fn == nil {
		panic(fmt.Sprintf("registerCn115Proto: op %d has nil handler", op))
	}
	if _, dup := cn115ProtoHandlers[op]; dup {
		panic(fmt.Sprintf("registerCn115Proto: duplicate opcode %d", op))
	}
	if _, dup := cn115ProtoMaybeHandlers[op]; dup {
		panic(fmt.Sprintf("registerCn115Proto: opcode %d already registered as maybe", op))
	}
	cn115ProtoHandlers[op] = fn
}

func registerCn115ProtoMaybe(op uint16, fn func(compatOpEnv) (bool, error)) {
	if fn == nil {
		panic(fmt.Sprintf("registerCn115ProtoMaybe: op %d has nil handler", op))
	}
	if _, dup := cn115ProtoHandlers[op]; dup {
		panic(fmt.Sprintf("registerCn115ProtoMaybe: opcode %d already registered", op))
	}
	if _, dup := cn115ProtoMaybeHandlers[op]; dup {
		panic(fmt.Sprintf("registerCn115ProtoMaybe: duplicate opcode %d", op))
	}
	cn115ProtoMaybeHandlers[op] = fn
}

// cn115ProtoDispatch 查找注册表;未登记的 opcode 返回 handled=false,
// 交给后面的 compat layer / 主循环处理。
func cn115ProtoDispatch(env compatOpEnv) (bool, error) {
	if fn, ok := cn115ProtoHandlers[env.op]; ok {
		return true, fn(env)
	}
	if fn, ok := cn115ProtoMaybeHandlers[env.op]; ok {
		return fn(env)
	}
	return false, nil
}
