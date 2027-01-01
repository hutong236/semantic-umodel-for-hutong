// Package storage 拥有全部 SQL：连接池、迁移器与各表仓库。事务边界由调用方（服务层）
// 通过 Store.Tx 界定；本包不做权限判断、不生成业务决策。
//
// 迁移器形态依据 2026-12-31 modernc.org/sqlite spike 结论：
//   - STRICT 表、JSON1（json_valid/json_extract）、触发器 RAISE(ABORT) 均按预期工作；
//   - 基线脚本自带 BEGIN IMMEDIATE/COMMIT，单次 Exec 原子提交，SQL 内容保持逐字不变；
//   - 脚本中途失败时驱动不会自动回滚，事务残留在该连接上：迁移器因此在专用连接执行，
//     失败后先显式 ROLLBACK 再关闭连接（spike 验证回滚后原库不变）；
//   - DSN `_txlock=immediate` 使 database/sql BeginTx 直接取写锁，配合写池
//     MaxOpenConns=1 实现单写多读；busy_timeout=5000 在持锁方未释放时最终返回 SQLITE_BUSY。
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/migrations"

	_ "modernc.org/sqlite"
)

// ErrNewerDatabase 表示库的 user_version 比程序支持的迁移更高，按 docs/development/02-database.md
// 第 4 节要求拒绝打开，避免新库被旧程序写入。
var ErrNewerDatabase = errors.New("storage: 数据库版本比程序支持的迁移更高")

// CurrentVersion 是本程序支持的最高迁移版本。
const CurrentVersion = 1

// readPoolSize 是读连接池上限；写池固定 1 条连接串行短事务。
const readPoolSize = 4

// Store 封装 SQLite 双连接池。Write 用于全部写事务（MaxOpenConns=1），Read 用于只读查询。
type Store struct {
	write *sql.DB
	read  *sql.DB
	path  string
}

// dsn 组装 modernc.org/sqlite 的部署参数（02-database.md 第 0 节）：
// busy_timeout 5000ms、WAL、synchronous=FULL、foreign_keys=ON、事务立即取写锁。
func dsn(path string) string {
	return "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)" +
		"&_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(FULL)" +
		"&_pragma=foreign_keys(ON)" +
		"&_txlock=immediate"
}

// Open 打开（必要时创建）数据库并执行迁移。迁移仅在 user_version=0 时执行 001 基线，
// 成功后置 user_version=1；失败保持原库内容不变；user_version>=1 跳过迁移直接复用。
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("storage: 创建数据目录: %w", err)
	}
	write, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("storage: 打开写连接: %w", err)
	}
	// 单写连接串行短事务；现代 Go 连接池语义：IdleConnTimeout 防止长期持有 WAL 读快照。
	write.SetMaxOpenConns(1)
	write.SetMaxIdleConns(1)
	write.SetConnMaxIdleTime(5 * time.Minute)

	read, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		_ = write.Close()
		return nil, fmt.Errorf("storage: 打开读连接: %w", err)
	}
	read.SetMaxOpenConns(readPoolSize)
	read.SetMaxIdleConns(readPoolSize)
	read.SetConnMaxIdleTime(5 * time.Minute)

	store := &Store{write: write, read: read, path: path}
	if err := store.migrate(ctx); err != nil {
		_ = write.Close()
		_ = read.Close()
		return nil, err
	}
	if err := store.verifyEngineCapabilities(ctx); err != nil {
		_ = write.Close()
		_ = read.Close()
		return nil, err
	}
	return store, nil
}

// ProbeUserVersion 只读探测库版本，供启动顺序在加载密钥前判断“库是否已有数据”。
// 文件不存在视为版本 0（全新空库）。
func ProbeUserVersion(ctx context.Context, path string) (int, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return 0, nil
	}
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return 0, fmt.Errorf("storage: 探测打开失败: %w", err)
	}
	defer func() { _ = db.Close() }()
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("storage: 探测 user_version: %w", err)
	}
	return version, nil
}

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.write.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("storage: 读取 user_version: %w", err)
	}
	switch {
	case version == 0:
		return s.applyBaseline(ctx)
	case version > CurrentVersion:
		return fmt.Errorf("storage: %w (库 user_version=%d, 程序支持=%d)", ErrNewerDatabase, version, CurrentVersion)
	default:
		return nil // 已迁移，重启跳过
	}
}

// applyBaseline 在专用连接上整脚本执行 001 基线。失败时显式 ROLLBACK 并关闭连接，
// 保证原库不变（spike 结论：modernc 驱动的多语句 Exec 中途失败不自动回滚）。
func (s *Store) applyBaseline(ctx context.Context) error {
	conn, err := s.write.Conn(ctx)
	if err != nil {
		return fmt.Errorf("storage: 取迁移专用连接: %w", err)
	}
	if _, err := conn.ExecContext(ctx, migrations.InitSQL()); err != nil {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		_ = conn.Close()
		return fmt.Errorf("storage: 执行 001 基线迁移: %w", err)
	}
	if err := conn.Close(); err != nil {
		return fmt.Errorf("storage: 归还迁移连接: %w", err)
	}
	var version int
	if err := s.write.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("storage: 复核 user_version: %w", err)
	}
	if version != 1 {
		return fmt.Errorf("storage: 迁移后 user_version=%d，应为 1", version)
	}
	return nil
}

// verifyEngineCapabilities 落实 02-database.md 的启动检查：STRICT 与 JSON1 函数可用。
func (s *Store) verifyEngineCapabilities(ctx context.Context) error {
	var ok int
	if err := s.write.QueryRowContext(ctx, "SELECT json_valid('{\"k\":1}')").Scan(&ok); err != nil || ok != 1 {
		return fmt.Errorf("storage: SQLite JSON1 函数不可用 (err=%v)", err)
	}
	// STRICT 探测表建在 TEMP 空间，连接关闭即消失，不影响业务库。
	_, err := s.write.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS strict_probe (id TEXT PRIMARY KEY) STRICT")
	if err != nil {
		return fmt.Errorf("storage: SQLite STRICT 表不可用: %w", err)
	}
	_, err = s.write.ExecContext(ctx, "DROP TABLE IF EXISTS temp.strict_probe")
	if err != nil {
		return fmt.Errorf("storage: 清理 STRICT 探测表: %w", err)
	}
	return nil
}

// Write 返回写连接池（MaxOpenConns=1，全部事务经 BeginTx 即 IMMEDIATE）。
func (s *Store) Write() *sql.DB { return s.write }

// Read 返回只读连接池。
func (s *Store) Read() *sql.DB { return s.read }

// Path 返回数据库文件路径。
func (s *Store) Path() string { return s.path }

// Tx 在写池上开启 IMMEDIATE 事务并执行 fn；fn 返回错误则回滚，否则提交。
func (s *Store) Tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	_, err := TxResult(ctx, s, func(tx *sql.Tx) (struct{}, error) {
		return struct{}{}, fn(tx)
	})
	return err
}

// TxResult 是带返回值的事务包装；fn 返回错误则回滚并透传错误，否则提交。
func TxResult[T any](ctx context.Context, s *Store, fn func(tx *sql.Tx) (T, error)) (T, error) {
	var zero T
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return zero, fmt.Errorf("storage: 开启事务: %w", err)
	}
	result, err := fn(tx)
	if err != nil {
		_ = tx.Rollback()
		return zero, err
	}
	if err := tx.Commit(); err != nil {
		return zero, fmt.Errorf("storage: 提交事务: %w", err)
	}
	return result, nil
}

// Health 检查迁移版本、双连接池可用性；不触发任何远端请求（/readyz 数据库部分使用）。
func (s *Store) Health(ctx context.Context) error {
	var version int
	if err := s.write.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("storage: 健康检查 user_version: %w", err)
	}
	if version != CurrentVersion {
		return fmt.Errorf("storage: 迁移未完成 (user_version=%d, 期望=%d)", version, CurrentVersion)
	}
	if err := s.read.PingContext(ctx); err != nil {
		return fmt.Errorf("storage: 读池不可用: %w", err)
	}
	return nil
}

// Close 关闭双连接池；多次调用安全。
func (s *Store) Close() error {
	return errors.Join(s.write.Close(), s.read.Close())
}

// InitSQL 返回内嵌的 001 基线脚本（测试断言其与文档逐字一致）。
func InitSQL() string { return migrations.InitSQL() }
