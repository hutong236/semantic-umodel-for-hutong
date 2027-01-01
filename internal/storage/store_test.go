package storage

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// openForTest 在临时目录打开一个完成迁移的 Store。
func openForTest(t *testing.T) *Store {
	t.Helper()
	return MustOpenForTest(t, "platform.db")
}

// MustOpenForTest 供其他包的集成测试复用：临时数据目录 + 已迁移空库。
func MustOpenForTest(t *testing.T, name string) *Store {
	t.Helper()
	dir := t.TempDir()
	store, err := Open(context.Background(), filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("打开存储失败: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestMigrateEmptyDatabase(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(context.Background(), filepath.Join(dir, "platform.db"))
	if err != nil {
		t.Fatalf("空库迁移失败: %v", err)
	}
	defer func() { _ = store.Close() }()

	var version int
	if err := store.write.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("读取 user_version: %v", err)
	}
	testkit.Expect(t, version, 1)

	// 21 张表全部创建。
	var tables int
	err = store.read.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table'
		 AND name NOT IN ('sqlite_sequence')`).Scan(&tables)
	if err != nil {
		t.Fatalf("统计表数量: %v", err)
	}
	testkit.Expect(t, tables, 21)

	// 触发器按 DDL 实际名称核对（docs/development/001-init.sql）。
	wantTriggers := []string{
		"target_identity", "config_no_update", "baseline_insert", "baseline_update",
		"preserve_baseline_graph", "output_no_update", "writable_job_only",
		"target_deactivate", "target_switch_busy", "run_target",
		"review_scope", "review_frozen", "preserve_unreviewed",
		"schedule_active_insert", "quality_scope_insert",
		"frozen_run_sources_insert", "frozen_run_steps_insert", "frozen_run_outputs_insert",
		"schedule_active_update", "quality_scope_update",
		"frozen_run_sources_update", "frozen_run_steps_update", "frozen_write_batches_update",
	}
	for _, name := range wantTriggers {
		var n int
		if err := store.read.QueryRow(
			`SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name=?`, name,
		).Scan(&n); err != nil || n != 1 {
			t.Fatalf("触发器 %s 缺失 (n=%d, err=%v)", name, n, err)
		}
	}

	var integrity string
	if err := store.write.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity_check=%s err=%v", integrity, err)
	}
	rows, err := store.write.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
	if rows.Next() {
		t.Fatalf("foreign_key_check 出现违规行")
	}
	_ = rows.Close()

	// 部署参数按 docs/development/02-database.md 落在每条连接上。
	var busy, fk, sync int
	if err := store.write.QueryRow("PRAGMA busy_timeout").Scan(&busy); err != nil {
		t.Fatalf("busy_timeout: %v", err)
	}
	if err := store.write.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("foreign_keys: %v", err)
	}
	if err := store.write.QueryRow("PRAGMA synchronous").Scan(&sync); err != nil {
		t.Fatalf("synchronous: %v", err)
	}
	testkit.Expect(t, []int{busy, fk, sync}, []int{5000, 1, 2}) // FULL=2

	var mode string
	if err := store.write.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	testkit.Expect(t, strings.ToLower(mode), "wal")
}

func TestMigrationFailureKeepsOriginalDatabase(t *testing.T) {
	dir := t.TempDir()
	// 构造 user_version=1 的“旧库”，迁移器必须跳过且不改动。
	store, err := Open(context.Background(), filepath.Join(dir, "platform.db"))
	if err != nil {
		t.Fatalf("准备旧库失败: %v", err)
	}
	if _, err := store.write.Exec(`INSERT INTO users
		 (id, login, password_hash, role, enabled, version, created_at, updated_at)
		 VALUES ('u1','admin','hash','admin',1,1,1,1)`); err != nil {
		t.Fatalf("写入旧库数据: %v", err)
	}
	_ = store.Close()

	// 再次打开：user_version=1 直接跳过迁移，数据保留。
	reopened, err := Open(context.Background(), filepath.Join(dir, "platform.db"))
	if err != nil {
		t.Fatalf("重启打开失败: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	var logins int
	if err := reopened.read.QueryRow("SELECT count(*) FROM users").Scan(&logins); err != nil {
		t.Fatalf("读取 users: %v", err)
	}
	testkit.Expect(t, logins, 1)
}

func TestOpenRejectsNewerDatabaseVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "platform.db")
	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("初始化失败: %v", err)
	}
	if _, err := store.write.Exec("PRAGMA user_version = 2"); err != nil {
		t.Fatalf("设置更高版本: %v", err)
	}
	_ = store.Close()

	if _, err := Open(context.Background(), path); err == nil {
		t.Fatalf("比程序更新的库应拒绝打开")
	}
}

func TestStoreHealth(t *testing.T) {
	store := openForTest(t)
	if err := store.Health(context.Background()); err != nil {
		t.Fatalf("健康检查失败: %v", err)
	}
	_ = store.Close()
	if err := store.Health(context.Background()); err == nil {
		t.Fatalf("关闭后健康检查应失败")
	}
}

func TestMigrationSQLMatchesDocument(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "development", "001-init.sql"))
	if err != nil {
		t.Fatalf("读取文档基线: %v", err)
	}
	testkit.Expect(t, InitSQL(), string(doc))
}
