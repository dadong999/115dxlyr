package characters

import (
	"context"
	"fmt"
	"time"
)

// CN 56.7.15 premium services stored in account_shop_contracts_cn.
const (
	BlackDiamondKind  byte   = 56
	BlackDiamondBonus uint16 = 32
)

// BlackDiamondUntil returns the account's Black Diamond expiry (unix seconds).
func (s *Store) BlackDiamondUntil(ctx context.Context, role int64) int64 {
	if s == nil || role <= 0 {
		return 0
	}
	var until int64
	if s.db.QueryRowContext(ctx, `SELECT p.expires FROM account_shop_contracts_cn p
		JOIN characters c ON p.account=c.account WHERE c.id=? AND p.kind=?`, role, BlackDiamondKind).Scan(&until) != nil {
		return 0
	}
	return until
}

func (s *Store) BlackDiamondActive(ctx context.Context, role int64) bool {
	return s.BlackDiamondUntil(ctx, role) > time.Now().Unix()
}

// GrantAccountPremium sets an account-level premium service for the given
// account string to now+days days (extending an existing later expiry).
func (s *Store) GrantAccountPremium(ctx context.Context, account string, kind byte, days int) (int64, error) {
	return s.grantAccountPremiumUntil(ctx, account, kind, time.Now().Add(time.Duration(days)*24*time.Hour).Unix())
}

func (s *Store) grantAccountPremiumUntil(ctx context.Context, account string, kind byte, until int64) (int64, error) {
	if s == nil || account == "" || kind == 0 || until <= 0 {
		return 0, fmt.Errorf("invalid account premium grant")
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS account_shop_contracts_cn(
        account TEXT NOT NULL, kind INTEGER NOT NULL CHECK(kind BETWEEN 1 AND 255),
        expires INTEGER NOT NULL CHECK(expires>0), PRIMARY KEY(account,kind))`); err != nil {
		return 0, err
	}
	var current int64
	_ = s.db.QueryRowContext(ctx, `SELECT expires FROM account_shop_contracts_cn WHERE account=? AND kind=?`, account, kind).Scan(&current)
	if until < current {
		until = current
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO account_shop_contracts_cn(account,kind,expires) VALUES(?,?,?)
		ON CONFLICT(account,kind) DO UPDATE SET expires=excluded.expires`, account, kind, until); err != nil {
		return 0, err
	}
	return until, nil
}

// PcRoom entitlements (网吧特权) are server-side only in the reference; the
// client has no separate membership notification packet in our captures.
func (s *Store) OpenPcRoomTable(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS account_pcroom_cn(account TEXT PRIMARY KEY, expires INTEGER NOT NULL CHECK(expires>0))`)
	return err
}

func (s *Store) GrantPcRoom(ctx context.Context, account string, days int) (int64, error) {
	if s == nil || account == "" || days <= 0 {
		return 0, fmt.Errorf("invalid pcroom grant")
	}
	if err := s.OpenPcRoomTable(ctx); err != nil {
		return 0, err
	}
	until := time.Now().Add(time.Duration(days) * 24 * time.Hour).Unix()
	var current int64
	_ = s.db.QueryRowContext(ctx, `SELECT expires FROM account_pcroom_cn WHERE account=?`, account).Scan(&current)
	if until < current {
		until = current
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO account_pcroom_cn(account,expires) VALUES(?,?)
		ON CONFLICT(account) DO UPDATE SET expires=excluded.expires`, account, until)
	return until, err
}

func (s *Store) PcRoomActive(ctx context.Context, role int64) bool {
	if s == nil || role <= 0 {
		return false
	}
	var active int
	if s.db.QueryRowContext(ctx, `SELECT 1 FROM sqlite_master WHERE type='table' AND name='account_pcroom_cn'`).Scan(&active) != nil || active == 0 {
		return false
	}
	var until int64
	if s.db.QueryRowContext(ctx, `SELECT p.expires FROM account_pcroom_cn p JOIN characters c ON p.account=c.account WHERE c.id=?`, role).Scan(&until) != nil {
		return false
	}
	return until > time.Now().Unix()
}
