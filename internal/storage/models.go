package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ModelSnapshotRow 是 model_snapshots 表行。
type ModelSnapshotRow struct {
	ID            string
	TargetID      string
	Fingerprint   string
	Compatibility string
	Document      string // JSON 完整副本
	ReadAt        int64
}

// UpsertModelSnapshot 保存模型副本：相同完整指纹刷新读取时间，否则插入新行
// （02-database.md 第 1 节：相同完整指纹刷新读取时间；读取失败不覆盖）。
func (s *Store) UpsertModelSnapshot(ctx context.Context, row ModelSnapshotRow) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		return s.UpsertModelSnapshotTx(tx, row)
	})
}

// UpsertModelSnapshotTx 在事务内保存模型副本。
func (s *Store) UpsertModelSnapshotTx(tx *sql.Tx, row ModelSnapshotRow) error {
	_, err := tx.Exec(`INSERT INTO model_snapshots
		(id, target_id, fingerprint, compatibility, document, read_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(target_id, fingerprint) DO UPDATE SET
			compatibility = excluded.compatibility, document = excluded.document, read_at = excluded.read_at`,
		row.ID, row.TargetID, row.Fingerprint, row.Compatibility, row.Document, row.ReadAt)
	if err != nil {
		return fmt.Errorf("storage: 保存模型副本: %w", err)
	}
	return nil
}

// LatestModelSnapshot 读取目标最新模型副本（按 read_at 倒序）；ErrNotFound 表示无副本。
func (s *Store) LatestModelSnapshot(ctx context.Context, targetID string) (ModelSnapshotRow, error) {
	row := s.read.QueryRowContext(ctx, `SELECT id, target_id, fingerprint, compatibility, document, read_at
		FROM model_snapshots WHERE target_id = ? ORDER BY read_at DESC LIMIT 1`, targetID)
	var r ModelSnapshotRow
	if err := row.Scan(&r.ID, &r.TargetID, &r.Fingerprint, &r.Compatibility, &r.Document, &r.ReadAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ModelSnapshotRow{}, ErrNotFound
		}
		return ModelSnapshotRow{}, fmt.Errorf("storage: 读取模型副本: %w", err)
	}
	return r, nil
}
