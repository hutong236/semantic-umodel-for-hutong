package storage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// AuditEntry 是 audit_logs 表行。Detail 是调用方脱敏后的 JSON 文本。
type AuditEntry struct {
	ID        string
	TargetID  string // 可空
	ActorID   string // 可空（系统事件）
	RequestID string
	Action    string
	Resource  string
	Outcome   string
	Detail    []byte
	CreatedAt int64
}

// AuditFilter 是审计查询条件：from 闭、to 开，按 created_at DESC、id DESC 排序。
type AuditFilter struct {
	TargetID string
	Action   string
	ActorID  string
	From     *int64
	To       *int64
	Limit    int
	Cursor   string
}

// auditCursor 是不透明游标（base64url JSON）。与过滤条件绑定校验由服务层负责。
type auditCursor struct {
	CreatedAt int64  `json:"t"`
	ID        string `json:"i"`
}

// AppendAudit 追加一条审计记录（自持事务）。
func (s *Store) AppendAudit(ctx context.Context, e AuditEntry) error {
	if err := insertAudit(s.write, ctx, e); err != nil {
		return fmt.Errorf("storage: 写审计日志: %w", err)
	}
	return nil
}

// InsertAuditTx 在调用方事务内追加审计（T1 受理审计与业务写入同事务原子生效）。
func (s *Store) InsertAuditTx(tx *sql.Tx, e AuditEntry) error {
	if err := insertAudit(tx, context.Background(), e); err != nil {
		return fmt.Errorf("storage: 写审计日志: %w", err)
	}
	return nil
}

// insertAudit 向 execer（写连接池或事务）插入审计行，共享列装配逻辑。
func insertAudit(exec interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, ctx context.Context, e AuditEntry) error {
	var target, actor any
	if e.TargetID != "" {
		target = e.TargetID
	}
	if e.ActorID != "" {
		actor = e.ActorID
	}
	detail := e.Detail
	if len(detail) == 0 {
		detail = []byte("{}")
	}
	_, err := exec.ExecContext(ctx, `INSERT INTO audit_logs
		(id, target_id, actor_id, request_id, action, resource, outcome, detail, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, target, actor, e.RequestID, e.Action, e.Resource, e.Outcome, string(detail), e.CreatedAt)
	return err
}

// QueryAudits 按 created_at DESC、id DESC 分页查询；返回 items 与 next_cursor（空表示结束）。
func (s *Store) QueryAudits(ctx context.Context, f AuditFilter) ([]AuditEntry, string, error) {
	query := `SELECT id, target_id, actor_id, request_id, action, resource, outcome, detail, created_at
		FROM audit_logs`
	where := []string{}
	args := []any{}
	if f.TargetID != "" {
		where = append(where, "target_id = ?")
		args = append(args, f.TargetID)
	}
	if f.Action != "" {
		where = append(where, "action = ?")
		args = append(args, f.Action)
	}
	if f.ActorID != "" {
		where = append(where, "actor_id = ?")
		args = append(args, f.ActorID)
	}
	if f.From != nil {
		where = append(where, "created_at >= ?")
		args = append(args, *f.From)
	}
	if f.To != nil {
		where = append(where, "created_at < ?")
		args = append(args, *f.To)
	}
	if f.Cursor != "" {
		cur, err := decodeAuditCursor(f.Cursor)
		if err != nil {
			return nil, "", fmt.Errorf("storage: 游标解码: %w", err)
		}
		where = append(where, "(created_at < ? OR (created_at = ? AND id < ?))")
		args = append(args, cur.CreatedAt, cur.CreatedAt, cur.ID)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, f.Limit+1)

	rows, err := s.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("storage: 查询审计: %w", err)
	}
	defer func() { _ = rows.Close() }()
	entries := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var target, actor sql.NullString
		if err := rows.Scan(&e.ID, &target, &actor, &e.RequestID, &e.Action,
			&e.Resource, &e.Outcome, &e.Detail, &e.CreatedAt); err != nil {
			return nil, "", fmt.Errorf("storage: 读取审计行: %w", err)
		}
		e.TargetID = target.String
		e.ActorID = actor.String
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("storage: 迭代审计: %w", err)
	}
	next := ""
	if len(entries) > f.Limit {
		last := entries[f.Limit-1]
		entries = entries[:f.Limit]
		next = encodeAuditCursor(auditCursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}
	return entries, next, nil
}

func encodeAuditCursor(c auditCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeAuditCursor(s string) (auditCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return auditCursor{}, err
	}
	var c auditCursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return auditCursor{}, err
	}
	if c.ID == "" || c.CreatedAt <= 0 {
		return auditCursor{}, errors.New("storage: 游标字段缺失")
	}
	return c, nil
}
