package characters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"fmt"
	"time"
)

// reserveRewardRequest takes the SQLite write lock before reading balances.
// The caller's transaction rolls the receipt back if any later step fails.
func reserveRewardRequest(ctx context.Context, tx *sql.Tx, role int64, key string, request []byte, result uint32) (uint32, bool, error) {
	digest := sha256.Sum256(request)
	res, err := tx.ExecContext(ctx, `INSERT INTO item_use_replay(character_id,operation_key,request_hash,response,created_at)
        VALUES(?,?,?,?,?) ON CONFLICT(character_id,operation_key) DO NOTHING`, role, key, digest[:], binary.LittleEndian.AppendUint32(nil, result), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, false, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return 0, false, err
	} else if n == 1 {
		return result, false, nil
	}
	var saved, response []byte
	if err = tx.QueryRowContext(ctx, "SELECT request_hash,response FROM item_use_replay WHERE character_id=? AND operation_key=?", role, key).Scan(&saved, &response); err != nil {
		return 0, false, err
	}
	if len(response) != 4 || !bytes.Equal(saved, digest[:]) {
		return 0, false, fmt.Errorf("conflicting reward request")
	}
	return binary.LittleEndian.Uint32(response), true, nil
}
