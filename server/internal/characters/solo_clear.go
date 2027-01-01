package characters

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (s *Store) openSoloRewards(ctx context.Context, role int64, content uint16, week string) error {
	if role <= 0 || content == 0 || strings.TrimSpace(week) == "" {
		return fmt.Errorf("invalid solo reward identity")
	}
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS solo_clear_rewards(
		character_id INTEGER NOT NULL, run TEXT NOT NULL, content INTEGER NOT NULL,
		week TEXT NOT NULL, created INTEGER NOT NULL, PRIMARY KEY(character_id,run));
		CREATE INDEX IF NOT EXISTS solo_clear_weekly ON solo_clear_rewards(character_id,content,week)`)
	return err
}

// SoloRewardCount is only a preview. SettleSolo rechecks the limit as part
// of the transaction that delivers the rewards.
func (s *Store) SoloRewardCount(ctx context.Context, role int64, content uint16, week string) (int, error) {
	if err := s.openSoloRewards(ctx, role, content, week); err != nil {
		return 0, err
	}
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM solo_clear_rewards
		WHERE character_id=c.id AND content=? AND week=?) FROM characters c
		WHERE c.id=? AND c.account='local-stage1'`, content, week, role).Scan(&count)
	return count, err
}

// SettleSolo reserves one weekly reward and delivers one CN mail per
// attachment. Receipts survive mail claims and weekly resets. A retry may
// have rolled different items, but only the first committed roll is sent.
func (s *Store) SettleSolo(ctx context.Context, role int64, run string, content uint16, week string, limit int, items []MailAttachment) (bool, error) {
	return s.settleSolo(ctx, role, run, content, week, limit, items, false)
}

// SettleSoloDirect pays ordinary verified clear rewards directly to inventory.
// It shares exactly the same receipt namespace as legacy mail settlement.
func (s *Store) SettleSoloDirect(ctx context.Context, role int64, run string, content uint16, week string, limit int, items []MailAttachment) (bool, error) {
	return s.settleSolo(ctx, role, run, content, week, limit, items, true)
}
func (s *Store) settleSolo(ctx context.Context, role int64, run string, content uint16, week string, limit int, items []MailAttachment, direct bool) (bool, error) {
	if strings.TrimSpace(run) == "" || limit <= 0 || len(items) == 0 {
		return false, fmt.Errorf("invalid solo clear")
	}
	for _, item := range items {
		if !(CNMail{Attachment: item}).Supported() {
			return false, fmt.Errorf("unsupported solo reward %d", item.Template)
		}
	}
	if err := s.openSoloRewards(ctx, role, content, week); err != nil {
		return false, err
	}
	if err := s.OpenMail(ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	// Make the first SQL statement a conditional write, so two SQLite
	// connections cannot both reserve the last available reward.
	r, err := tx.ExecContext(ctx, `INSERT INTO solo_clear_rewards(character_id,run,content,week,created)
		SELECT c.id,?,?,?,? FROM characters c WHERE c.id=? AND c.account='local-stage1'
		AND (SELECT count(*) FROM solo_clear_rewards WHERE character_id=c.id AND content=? AND week=?) < ?
		ON CONFLICT(character_id,run) DO NOTHING`, run, content, week, now, role, content, week, limit)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		var previous sql.NullInt64
		err = tx.QueryRowContext(ctx, `SELECT r.content FROM characters c LEFT JOIN solo_clear_rewards r
			ON r.character_id=c.id AND r.run=? WHERE c.id=? AND c.account='local-stage1'`, run, role).Scan(&previous)
		if err != nil {
			return false, err
		}
		if previous.Valid && previous.Int64 != int64(content) {
			return false, fmt.Errorf("solo clear content conflict")
		}
		return previous.Valid, nil
	}
	if direct {
		items, err = s.deliverSoloClearDirect(ctx, tx, role, run, items)
		if err != nil {
			return false, err
		}
	}
	// CNMailLimit is the visible page size. PendingCNMail returns the
	// oldest unclaimed items, so overflow becomes visible after claims.
	for i, item := range items {
		payload, err := json.Marshal(MailAssets{Items: []MailAttachment{item}})
		if err != nil {
			return false, err
		}
		var id int64
		err = tx.QueryRowContext(ctx, `INSERT INTO mail_text_v106(sender_id,recipient_id,sender_name,body,created,state,request_key)
			VALUES(0,?,'地下城系统','请领取本次单人通关奖励。',?,1,?) RETURNING id`,
			role, now, fmt.Sprintf("solo:%d:%s:%d", role, run, i)).Scan(&id)
		if err != nil {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO mail_assets_v109(mail_id,payload) VALUES(?,?)`, id, string(payload)); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
