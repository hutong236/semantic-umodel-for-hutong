package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// ErrNotFound 是各仓库对 sql.ErrNoRows 的统一语义包装。
var ErrNotFound = errors.New("storage: 记录不存在")

// ErrRevisionConflict 表示条件更新（If-Match）行数不为 1，由服务层映射 412。
var ErrRevisionConflict = errors.New("storage: 修订号不匹配")

// User 是 users 表行；口令哈希单独返回，不放进结构体以免误入响应。
type User struct {
	ID        string
	Login     string
	Role      string
	Enabled   bool
	Version   int
	CreatedAt int64
	UpdatedAt int64
}

// SessionRow 是 sessions 表行。令牌与 CSRF 只存 SHA-256 摘要。
type SessionRow struct {
	TokenHash string
	UserID    string
	CSRFHash  string
	ExpiresAt int64
	CreatedAt int64
}

const userColumns = "id, login, role, enabled, version, created_at, updated_at"

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var enabled int
	if err := row.Scan(&u.ID, &u.Login, &u.Role, &enabled, &u.Version, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return User{}, err
	}
	u.Enabled = enabled == 1
	return u, nil
}

// CreateUser 插入账号（password_hash 由调用方以 argon2id 预先计算）。
func (s *Store) CreateUser(ctx context.Context, u User, passwordHash string) error {
	_, err := s.write.ExecContext(ctx, `INSERT INTO users
		(id, login, password_hash, role, enabled, version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Login, passwordHash, u.Role, boolToInt(u.Enabled), u.Version, u.CreatedAt, u.UpdatedAt)
	if err != nil {
		return fmt.Errorf("storage: 创建用户 %s: %w", u.Login, err)
	}
	return nil
}

// CreateUserTx 在事务内插入账号（首次管理员初始化使用）。
func (s *Store) CreateUserTx(tx *sql.Tx, u User, passwordHash string) error {
	_, err := tx.Exec(`INSERT INTO users
		(id, login, password_hash, role, enabled, version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Login, passwordHash, u.Role, boolToInt(u.Enabled), u.Version, u.CreatedAt, u.UpdatedAt)
	if err != nil {
		return fmt.Errorf("storage: 创建用户 %s: %w", u.Login, err)
	}
	return nil
}

// UserByLogin 按登录名（大小写不敏感，DDL COLLATE NOCASE）取账号与口令哈希。
func (s *Store) UserByLogin(ctx context.Context, login string) (User, string, error) {
	var u User
	var hash string
	row := s.read.QueryRowContext(ctx,
		`SELECT `+userColumns+`, password_hash FROM users WHERE login = ?`, login)
	if err := row.Scan(&u.ID, &u.Login, &u.Role, &u.Enabled, &u.Version, &u.CreatedAt, &u.UpdatedAt, &hash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, "", ErrNotFound
		}
		return User{}, "", fmt.Errorf("storage: 按登录名查询: %w", err)
	}
	return u, hash, nil
}

// UserByID 按主键取账号与口令哈希。
func (s *Store) UserByID(ctx context.Context, id string) (User, string, error) {
	var u User
	var hash string
	row := s.read.QueryRowContext(ctx,
		`SELECT `+userColumns+`, password_hash FROM users WHERE id = ?`, id)
	if err := row.Scan(&u.ID, &u.Login, &u.Role, &u.Enabled, &u.Version, &u.CreatedAt, &u.UpdatedAt, &hash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, "", ErrNotFound
		}
		return User{}, "", fmt.Errorf("storage: 按主键查询用户: %w", err)
	}
	return u, hash, nil
}

// ListUsers 按创建顺序分页列出账号；cursor 为上一个返回的 user id。
func (s *Store) ListUsers(ctx context.Context, limit int, cursor string) ([]User, string, error) {
	query := `SELECT ` + userColumns + ` FROM users`
	args := []any{}
	if cursor != "" {
		query += ` WHERE id > ?`
		args = append(args, cursor)
	}
	query += ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("storage: 列出用户: %w", err)
	}
	defer func() { _ = rows.Close() }()
	users := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, "", fmt.Errorf("storage: 读取用户行: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("storage: 迭代用户: %w", err)
	}
	next := ""
	if len(users) > limit {
		users = users[:limit]
		next = users[len(users)-1].ID
	}
	return users, next, nil
}

// EnabledAdminCountTx 在事务内统计启用的 admin 数量，供最后一个管理员保护使用。
func (s *Store) EnabledAdminCountTx(tx *sql.Tx) (int, error) {
	var n int
	if err := tx.QueryRow("SELECT count(*) FROM users WHERE role='admin' AND enabled=1").Scan(&n); err != nil {
		return 0, fmt.Errorf("storage: 统计启用管理员: %w", err)
	}
	return n, nil
}

// DisableUserTx 在同一事务内禁用账号并吊销其全部会话（测试与账号管理共用）。
func (s *Store) DisableUserTx(tx *sql.Tx, id string, now int64) error {
	res, err := tx.Exec("UPDATE users SET enabled=0, version=version+1, updated_at=? WHERE id=?", now, id)
	if err != nil {
		return fmt.Errorf("storage: 禁用用户: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	if _, err := tx.Exec("DELETE FROM sessions WHERE user_id=?", id); err != nil {
		return fmt.Errorf("storage: 吊销用户会话: %w", err)
	}
	return nil
}

// CreateSession 在独立写事务中插入会话行（测试辅助；登录路径走 CreateSessionTx）。
func (s *Store) CreateSession(ctx context.Context, row SessionRow) error {
	return s.Tx(ctx, func(tx *sql.Tx) error { return s.CreateSessionTx(tx, row) })
}

// CreateSessionTx 在给定事务内插入会话行（调用方生成 token 并只传摘要）。
func (s *Store) CreateSessionTx(tx *sql.Tx, row SessionRow) error {
	_, err := tx.Exec(`INSERT INTO sessions
		(token_hash, user_id, csrf_hash, expires_at, created_at) VALUES (?, ?, ?, ?, ?)`,
		row.TokenHash, row.UserID, row.CSRFHash, row.ExpiresAt, row.CreatedAt)
	if err != nil {
		return fmt.Errorf("storage: 写入会话: %w", err)
	}
	return nil
}

// SessionWithUser 按 token 摘要取会话行与所属账号。
func (s *Store) SessionWithUser(ctx context.Context, tokenHash string) (SessionRow, User, error) {
	var row SessionRow
	var u User
	var enabled int
	const q = `SELECT s.token_hash, s.user_id, s.csrf_hash, s.expires_at, s.created_at,
		u.id, u.login, u.role, u.enabled, u.version, u.created_at, u.updated_at
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ?`
	err := s.read.QueryRowContext(ctx, q, tokenHash).
		Scan(&row.TokenHash, &row.UserID, &row.CSRFHash, &row.ExpiresAt, &row.CreatedAt,
			&u.ID, &u.Login, &u.Role, &enabled, &u.Version, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SessionRow{}, User{}, ErrNotFound
		}
		return SessionRow{}, User{}, fmt.Errorf("storage: 查询会话: %w", err)
	}
	u.Enabled = enabled == 1
	return row, u, nil
}

// DeleteSession 按 token 摘要删除会话；幂等。
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	if _, err := s.write.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash=?", tokenHash); err != nil {
		return fmt.Errorf("storage: 删除会话: %w", err)
	}
	return nil
}

// DeleteExpiredSessionsTx 在事务内清理过期会话行（登录时调用），返回删除数量。
func (s *Store) DeleteExpiredSessionsTx(tx *sql.Tx, now int64) (int64, error) {
	res, err := tx.Exec("DELETE FROM sessions WHERE expires_at <= ?", now)
	if err != nil {
		return 0, fmt.Errorf("storage: 清理过期会话: %w", err)
	}
	return res.RowsAffected()
}

// DeleteUserSessionsTx 在事务内删除某账号全部会话（改密/禁用/改角色共用）。
func (s *Store) DeleteUserSessionsTx(tx *sql.Tx, userID string) error {
	if _, err := tx.Exec("DELETE FROM sessions WHERE user_id=?", userID); err != nil {
		return fmt.Errorf("storage: 吊销用户会话: %w", err)
	}
	return nil
}

// UpdateUserTx 在事务内按版本条件更新账号并吊销会话；行数不为 1 返回 ErrRevisionConflict。
func (s *Store) UpdateUserTx(tx *sql.Tx, id string, expectedVersion int,
	role *string, enabled *bool, passwordHash *string, now int64) (User, error) {
	sets := []string{"version = version + 1", "updated_at = ?"}
	args := []any{now}
	if role != nil {
		sets = append(sets, "role = ?")
		args = append(args, *role)
	}
	if enabled != nil {
		sets = append(sets, "enabled = ?")
		args = append(args, boolToInt(*enabled))
	}
	if passwordHash != nil {
		sets = append(sets, "password_hash = ?")
		args = append(args, *passwordHash)
	}
	args = append(args, id, expectedVersion)
	res, err := tx.Exec(
		"UPDATE users SET "+strings.Join(sets, ", ")+" WHERE id=? AND version=?", args...)
	if err != nil {
		return User{}, fmt.Errorf("storage: 更新用户: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return User{}, ErrRevisionConflict
	}
	u, err := scanUser(tx.QueryRow("SELECT "+userColumns+" FROM users WHERE id=?", id))
	if err != nil {
		return User{}, fmt.Errorf("storage: 读回用户: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM sessions WHERE user_id=?", id); err != nil {
		return User{}, fmt.Errorf("storage: 吊销用户会话: %w", err)
	}
	return u, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
