package storage

import (
	"database/sql"
	"errors"
	"fmt"
)

// 事务内读取辅助：任务准入（T1）在单个短事务内完成全部检查，本文件为各读取
// 提供 Tx 变体（与对应的非事务版本共享扫描逻辑）。

// TargetByIDTx 在事务内读取目标。
func (s *Store) TargetByIDTx(tx *sql.Tx, id string) (Target, error) {
	t, err := scanTarget(tx.QueryRow(`SELECT `+targetColumns+` FROM targets WHERE id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Target{}, ErrNotFound
		}
		return Target{}, fmt.Errorf("storage: 读取目标: %w", err)
	}
	return t, nil
}

// ActiveRunTx 在事务内读取活动任务。
func (s *Store) ActiveRunTx(tx *sql.Tx) (RunRow, error) {
	r, err := scanRun(tx.QueryRow(`` + runColumns + ` FROM runs WHERE status IN ('queued','running')`))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RunRow{}, ErrNotFound
		}
		return RunRow{}, fmt.Errorf("storage: 读取活动任务: %w", err)
	}
	return r, nil
}

// RunByIDAnyTx 在事务内按 ID 读取运行（跨目标）。
func (s *Store) RunByIDAnyTx(tx *sql.Tx, id string) (RunRow, error) {
	r, err := scanRun(tx.QueryRow(``+runColumns+` FROM runs WHERE id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RunRow{}, ErrNotFound
		}
		return RunRow{}, fmt.Errorf("storage: 读取运行: %w", err)
	}
	return r, nil
}

// LatestConfigTx 在事务内读取组件在 atRevision（含）之前的最新版本。
func (s *Store) LatestConfigTx(tx *sql.Tx, targetID, component, source, compatibility string, atRevision int) ([]byte, int, error) {
	var body []byte
	var revision int
	err := tx.QueryRow(`SELECT body, revision FROM config_versions
		WHERE target_id = ? AND component = ? AND source = ? AND compatibility = ? AND revision <= ?
		ORDER BY revision DESC LIMIT 1`,
		targetID, component, source, compatibility, atRevision).Scan(&body, &revision)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, ErrNotFound
		}
		return nil, 0, fmt.Errorf("storage: 读取配置版本 %s: %w", component, err)
	}
	return body, revision, nil
}

// LatestModelSnapshotTx 在事务内读取目标最新模型副本。
func (s *Store) LatestModelSnapshotTx(tx *sql.Tx, targetID string) (ModelSnapshotRow, error) {
	var r ModelSnapshotRow
	err := tx.QueryRow(`SELECT id, target_id, fingerprint, compatibility, document, read_at
		FROM model_snapshots WHERE target_id = ? ORDER BY read_at DESC LIMIT 1`, targetID).
		Scan(&r.ID, &r.TargetID, &r.Fingerprint, &r.Compatibility, &r.Document, &r.ReadAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ModelSnapshotRow{}, ErrNotFound
		}
		return ModelSnapshotRow{}, fmt.Errorf("storage: 读取模型副本: %w", err)
	}
	return r, nil
}

// CurrentSnapshotTx 在事务内读取该目标该来源的 current 快照。
func (s *Store) CurrentSnapshotTx(tx *sql.Tx, targetID, source string) (SnapshotRow, error) {
	row, err := scanSnapshot(tx.QueryRow(`SELECT `+snapshotColumns+` FROM snapshots
		WHERE target_id = ? AND source = ? AND current = 1`, targetID, source))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SnapshotRow{}, ErrNotFound
		}
		return SnapshotRow{}, fmt.Errorf("storage: 读取当前快照: %w", err)
	}
	return row, nil
}

// IdempotencyGetTx 在事务内读取幂等记录。
func (s *Store) IdempotencyGetTx(tx *sql.Tx, scope, requestKey string) (digest string, statusCode int, response string, err error) {
	err = tx.QueryRow(`SELECT body_digest, status_code, response FROM idempotency
		WHERE scope = ? AND request_key = ?`, scope, requestKey).Scan(&digest, &statusCode, &response)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, "", ErrNotFound
	}
	if err != nil {
		return "", 0, "", fmt.Errorf("storage: 读取幂等记录: %w", err)
	}
	return digest, statusCode, response, nil
}

// CredentialTx 在事务内读取凭据行。
func (s *Store) CredentialTx(tx *sql.Tx, targetID, owner string) (CredentialRow, error) {
	var c CredentialRow
	err := tx.QueryRow(`SELECT target_id, owner, version, key_id, nonce, ciphertext, updated_at
		FROM credentials WHERE target_id = ? AND owner = ?`, targetID, owner).
		Scan(&c.TargetID, &c.Owner, &c.Version, &c.KeyID, &c.Nonce, &c.Ciphertext, &c.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CredentialRow{}, ErrNotFound
		}
		return CredentialRow{}, fmt.Errorf("storage: 读取凭据: %w", err)
	}
	return c, nil
}

// WriteBatchListTx 在事务内读取运行的批次。
func (s *Store) WriteBatchListTx(tx *sql.Tx, runID string) ([]WriteBatchRow, error) {
	rows, err := tx.Query(`SELECT run_id, seq, kind, state, request_key, digest, planned, confirmed,
		error_code, sent_at, ended_at FROM write_batches WHERE run_id = ? ORDER BY seq`, runID)
	if err != nil {
		return nil, fmt.Errorf("storage: 读取批次: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []WriteBatchRow{}
	for rows.Next() {
		var r WriteBatchRow
		var errorCode sql.NullString
		var sentAt, endedAt sql.NullInt64
		if err := rows.Scan(&r.RunID, &r.Seq, &r.Kind, &r.State, &r.RequestKey, &r.Digest,
			&r.Planned, &r.Confirmed, &errorCode, &sentAt, &endedAt); err != nil {
			return nil, fmt.Errorf("storage: 读取批次行: %w", err)
		}
		r.ErrorCode = errorCode.String
		if sentAt.Valid {
			v := sentAt.Int64
			r.SentAt = &v
		}
		if endedAt.Valid {
			v := endedAt.Int64
			r.EndedAt = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
