package main

import (
	"context"
	"encoding/binary"
	"fmt"

	"dnflocal/internal/characters"
)

// 冒险团三类变更(1469/1470 角色登记、2139 图鉴登记、1406 商店购买)的稳定
// 重放身份,对照 C# Cn110ExplorerWireReplayR144:
//
//	BindCharacterRegistration(account, opcode, sequence, request)
//	BookRegistration(account, character, sequence, request)
//	Purchase(account, character, sequence, request)
//
// 三者最终都落到 Cn110EconomicWireReplayR130.Resolve:包序列号是传输域的,
// 重连后会被复用,因此同一序列号下**完全相同**的请求重放时沿用原键(幂等),
// 而同一序列号下的**不同**请求会被重新绑定到新键。Go 早前用
// fmt.Sprintf("book:%d:%x", id, plain) 直接拼请求内容,既没有序列号概念,
// 也让"同一序列号换了请求"与"重放"无法区分。
//
// 这里的 family 命名与 C# 完全一致:
const (
	explorerReplayBook     = "explorer-book"
	explorerReplayPurchase = "explorer-purchase"
)

// explorerRegistrationFamily 对应 C# $"explorer-character-{opcode}"。
func explorerRegistrationFamily(opcode uint16) string {
	return fmt.Sprintf("explorer-character-%d", opcode)
}

// frameSequence 读取 CN 帧头里的包序列号(C# 用 frame.Span.Slice(11) 的 u16)。
// 帧长不足 13 字节时返回 0。
func frameSequence(raw []byte) uint16 {
	if len(raw) < 13 {
		return 0
	}
	return binary.LittleEndian.Uint16(raw[11:13])
}

// explorerAccountOf 返回角色所属账号,供重放键使用。Role 不携带账号字段,
// 因此从存储读取;读取失败时返回错误,调用方按 C# 的语义拒绝该请求。
func explorerAccountOf(ctx context.Context, store *characters.Store, role int64) (string, error) {
	if store == nil || role <= 0 {
		return "", fmt.Errorf("explorer replay store is unavailable")
	}
	account, err := store.AccountOf(ctx, role)
	if err != nil {
		return "", err
	}
	if account == "" {
		return "", fmt.Errorf("explorer replay store is unavailable")
	}
	return account, nil
}

// explorerReplayKey 解析一个冒险团变更的稳定操作键。解析失败时返回错误,
// 调用方必须像 C# 那样拒绝该请求(C# 抛 InvalidOperationException 后
// 回 PurchaseReply(false, 3))。
func explorerReplayKey(ctx context.Context, store *characters.Store, role int64, family string, sequence uint16, request []byte) (string, error) {
	account, err := explorerAccountOf(ctx, store, role)
	if err != nil {
		return "", err
	}
	return store.EconomicReplayKey(ctx, account, role, family, sequence, request)
}

// explorerBindRegistration 对应 C# BindCharacterRegistration:只解析键、不消费,
// 解析失败即视为重放冲突。用于 1469/1470 这类本身幂等(按 job/growth 唯一)
// 但仍需拒绝"同序列号换请求"的入口。
func explorerBindRegistration(ctx context.Context, store *characters.Store, role int64, opcode, sequence uint16, request []byte) bool {
	if _, err := explorerReplayKey(ctx, store, role, explorerRegistrationFamily(opcode), sequence, request); err != nil {
		return false
	}
	return true
}
