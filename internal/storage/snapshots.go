package storage

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// SnapshotRow 是 snapshots 表行。Payload 为 gzip JSON（02-database.md 第 1 节）。
type SnapshotRow struct {
	ID         string
	TargetID   string
	Source     string
	Generation int64
	ObservedAt int64
	Catalog    string // JSON 文本（字段目录）
	Meta       string // JSON 文本（参数摘要、窗口、计数、缺失提示）
	Payload    []byte // gzip JSON：{"records":{...},"hints":[...]}
	Current    bool
}

// GzipJSON 序列化 v 并压缩；DecodeGzipJSON 为其逆操作。
func GzipJSON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("storage: 序列化快照载荷: %w", err)
	}
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(raw); err != nil {
		return nil, fmt.Errorf("storage: 压缩快照载荷: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("storage: 关闭 gzip: %w", err)
	}
	return buf.Bytes(), nil
}

// DecodeGzipJSON 解压并反序列化快照载荷。
func DecodeGzipJSON(payload []byte, v any) error {
	r, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("storage: 解压快照载荷: %w", err)
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("storage: 读取快照载荷: %w", err)
	}
	if err := r.Close(); err != nil {
		return fmt.Errorf("storage: 关闭 gzip: %w", err)
	}
	return json.Unmarshal(raw, v)
}

// PublishSnapshotTx 在事务内执行 T2 成功路径：撤销该源旧 current，插入新快照
// （current=1）。失败由调用方回滚，旧 current 保持不变。
func (s *Store) PublishSnapshotTx(tx *sql.Tx, row SnapshotRow) error {
	if _, err := tx.Exec(`UPDATE snapshots SET current = 0
		WHERE target_id = ? AND source = ? AND current = 1`, row.TargetID, row.Source); err != nil {
		return fmt.Errorf("storage: 撤销旧快照: %w", err)
	}
	current := 0
	if row.Current {
		current = 1
	}
	if _, err := tx.Exec(`INSERT INTO snapshots
		(id, target_id, source, generation, observed_at, catalog, meta, payload, current)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		row.ID, row.TargetID, row.Source, row.Generation, row.ObservedAt,
		row.Catalog, row.Meta, row.Payload, current); err != nil {
		return fmt.Errorf("storage: 插入快照: %w", err)
	}
	return nil
}

// PublishSnapshot 在同一事务内完成 T2 成功路径（撤销旧 current + 插入新快照）。
func (s *Store) PublishSnapshot(ctx context.Context, row SnapshotRow) error {
	return s.Tx(ctx, func(tx *sql.Tx) error { return s.PublishSnapshotTx(tx, row) })
}

const snapshotColumns = "id, target_id, source, generation, observed_at, catalog, meta, payload, current"

func scanSnapshot(row interface{ Scan(...any) error }) (SnapshotRow, error) {
	var r SnapshotRow
	var current int
	if err := row.Scan(&r.ID, &r.TargetID, &r.Source, &r.Generation, &r.ObservedAt,
		&r.Catalog, &r.Meta, &r.Payload, &current); err != nil {
		return SnapshotRow{}, err
	}
	r.Current = current == 1
	return r, nil
}

// CurrentSnapshot 读取该目标该来源的 current 快照；ErrNotFound 表示从未采集成功。
func (s *Store) CurrentSnapshot(ctx context.Context, targetID, source string) (SnapshotRow, error) {
	row := s.read.QueryRowContext(ctx, `SELECT `+snapshotColumns+` FROM snapshots
		WHERE target_id = ? AND source = ? AND current = 1`, targetID, source)
	snap, err := scanSnapshot(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SnapshotRow{}, ErrNotFound
		}
		return SnapshotRow{}, fmt.Errorf("storage: 读取当前快照: %w", err)
	}
	return snap, nil
}

// SnapshotByID 读取任意快照（含历史），供带标识查看与 records 过滤读取。
func (s *Store) SnapshotByID(ctx context.Context, targetID, snapshotID string) (SnapshotRow, error) {
	row := s.read.QueryRowContext(ctx, `SELECT `+snapshotColumns+` FROM snapshots
		WHERE target_id = ? AND id = ?`, targetID, snapshotID)
	snap, err := scanSnapshot(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SnapshotRow{}, ErrNotFound
		}
		return SnapshotRow{}, fmt.Errorf("storage: 读取快照: %w", err)
	}
	return snap, nil
}

// SnapshotPayload 是快照 payload 的解压形态。
type SnapshotPayload struct {
	Records map[string][]map[string]any `json:"records"`
	Hints   []string                    `json:"hints,omitempty"`
}

// NextGeneration 计算该目标该来源的下一个读取参数代次：连接摘要未变沿用原代次，
// 变更后 +1。参数摘要与代次都记录在快照 meta 里。
func (s *Store) NextGeneration(ctx context.Context, targetID, source, connectionDigest string) (int64, bool, error) {
	row := s.read.QueryRowContext(ctx, `SELECT generation, meta FROM snapshots
		WHERE target_id = ? AND source = ? ORDER BY generation DESC LIMIT 1`, targetID, source)
	var generation int64
	var meta string
	err := row.Scan(&generation, &meta)
	if errors.Is(err, sql.ErrNoRows) {
		return 1, true, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("storage: 读取代次: %w", err)
	}
	var metaObj struct {
		ConnectionDigest string `json:"connection_digest"`
	}
	if err := json.Unmarshal([]byte(meta), &metaObj); err != nil || metaObj.ConnectionDigest != connectionDigest {
		return generation + 1, true, nil
	}
	return generation, false, nil
}
