package main

import (
	"encoding/binary"
	"sort"
	"testing"

	"dnflocal/internal/characters"
)

type cn115ProtoSent struct {
	kind byte
	op   uint16
	body []byte
}

func cn115ProtoEnv(op uint16, raw, plain []byte, role *characters.Role, sent *[]cn115ProtoSent) compatOpEnv {
	return compatOpEnv{
		op:    op,
		raw:   raw,
		plain: plain,
		role:  role,
		send: func(kind byte, id uint16, payload []byte) error {
			*sent = append(*sent, cn115ProtoSent{kind: kind, op: id, body: append([]byte(nil), payload...)})
			return nil
		},
		event: func(map[string]any) {},
	}
}

// TestCn115ProtoRegistryDispatches 验证注册表里每个操作码都被 cn115OpsDispatch
// 认领且不会 panic(空帧/空 body 走完各协议自己的拒绝分支)。
func TestCn115ProtoRegistryDispatches(t *testing.T) {
	ops := make([]int, 0, len(cn115ProtoHandlers))
	for op := range cn115ProtoHandlers {
		ops = append(ops, int(op))
	}
	sort.Ints(ops)
	for _, n := range ops {
		op := uint16(n)
		var sent []cn115ProtoSent
		env := cn115ProtoEnv(op, make([]byte, 13), nil, &characters.Role{ID: 1}, &sent)
		handled, err := cn115OpsDispatch(env)
		if !handled {
			t.Errorf("opcode %d not handled by cn115 layer", op)
		}
		if err != nil {
			t.Errorf("opcode %d returned error: %v", op, err)
		}
	}
	if len(cn115ProtoHandlers) == 0 {
		t.Fatal("empty protocol registry")
	}
}

func TestCn115Op2UDPAck(t *testing.T) {
	var sent []cn115ProtoSent
	raw := make([]byte, 29)
	plain := make([]byte, 16)
	plain[0] = 2
	copy(plain[1:5], []byte{1, 2, 3, 4})
	binary.BigEndian.PutUint16(plain[9:11], 5000)
	binary.LittleEndian.PutUint32(plain[11:15], 1200)
	env := cn115ProtoEnv(2, raw, plain, &characters.Role{ID: 1}, &sent)
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(sent) != 1 || sent[0].kind != 1 || sent[0].op != 2 || len(sent[0].body) != 16 || sent[0].body[0] != 1 {
		t.Fatalf("unexpected op2 reply %+v", sent)
	}
}

func TestCn115Op25CompoundFailure(t *testing.T) {
	var sent []cn115ProtoSent
	plain := make([]byte, 16)
	binary.LittleEndian.PutUint32(plain[0:4], 3)
	binary.LittleEndian.PutUint16(plain[5:7], 1)
	env := cn115ProtoEnv(25, make([]byte, 29), plain, &characters.Role{ID: 1}, &sent)
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(sent) != 1 || sent[0].op != 25 || len(sent[0].body) != 8 || sent[0].body[1] != 19 {
		t.Fatalf("unexpected op25 reply %+v", sent)
	}
}

func TestCn115Op1431FriendMismatch(t *testing.T) {
	var sent []cn115ProtoSent
	body := make([]byte, 0, 64)
	body = binary.LittleEndian.AppendUint32(body, 2)
	body = append(body, 'a', 'b')
	body = binary.LittleEndian.AppendUint32(body, 2)
	body = append(body, 'c', 'd')
	body = append(body, make([]byte, 18)...)
	env := cn115ProtoEnv(1431, make([]byte, 13+len(body)), body, &characters.Role{ID: 1}, &sent)
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(sent) != 1 || sent[0].kind != 1 || sent[0].op != 1431 || string(sent[0].body) != "\x00\x01" {
		t.Fatalf("unexpected op1431 reply %+v", sent)
	}
}

func TestCn115Op135CharacterRenameReject(t *testing.T) {
	var sent []cn115ProtoSent
	raw := make([]byte, 29+16)
	body := make([]byte, 32)
	body[0] = 0
	binary.LittleEndian.PutUint32(body[1:5], 2)
	copy(body[5:7], "ab")
	binary.LittleEndian.PutUint32(body[7:11], 2)
	copy(body[11:13], "cd")
	body[13] = 5
	env := cn115ProtoEnv(135, raw, body, &characters.Role{ID: 1}, &sent)
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(sent) != 1 || sent[0].kind != 1 || sent[0].op != 135 || len(sent[0].body) != 3 || sent[0].body[0] != 0 || sent[0].body[1] != 2 {
		t.Fatalf("unexpected op135 reply %+v", sent)
	}
}
