package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// testConfig 在临时目录构造部署配置；WebDist 默认不存在。
func testConfig(t *testing.T) Config {
	t.Helper()
	return Config{
		DataDir: t.TempDir(),
		WebDist: filepath.Join(t.TempDir(), "missing-dist"),
	}
}

func TestStartEmptyDatabaseSequencesAndKey(t *testing.T) {
	cfg := testConfig(t)
	a, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("空库启动失败: %v", err)
	}
	defer func() { a.Close() }()

	// 密钥文件已生成，权限 0600。
	info, err := os.Stat(filepath.Join(cfg.DataDir, "master.key"))
	if err != nil {
		t.Fatalf("密钥文件未生成: %v", err)
	}
	testkit.Expect(t, info.Mode().Perm().String(), "-rw-------")

	// /healthz 免登录；/readyz 迁移完成后就绪。
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	testkit.Expect(t, rec.Code, http.StatusOK)
	testkit.Expect(t, strings.TrimSpace(rec.Body.String()), `{"ok":true}`)

	rec = httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	testkit.Expect(t, rec.Code, http.StatusOK)
}

func TestSecondInstanceRejectedByLock(t *testing.T) {
	cfg := testConfig(t)
	first, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("首个实例启动失败: %v", err)
	}
	defer func() { first.Close() }()

	// 第二实例无法取得排他锁，启动失败。
	_, err = Start(context.Background(), cfg)
	if err == nil {
		t.Fatalf("第二实例应启动失败")
	}
	if !strings.Contains(err.Error(), "占用") {
		t.Fatalf("错误应报告数据目录被占用: %v", err)
	}
}

func TestStartRefusesWhenDataExistsWithoutKey(t *testing.T) {
	cfg := testConfig(t)
	a, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("首次启动: %v", err)
	}
	a.Close()
	// 删除密钥文件模拟“已有数据缺密钥”。
	if err := os.Remove(filepath.Join(cfg.DataDir, "master.key")); err != nil {
		t.Fatalf("删除密钥: %v", err)
	}
	_, err = Start(context.Background(), cfg)
	if err == nil {
		t.Fatalf("缺密钥应拒绝启动")
	}
	// 未生成新密钥覆盖。
	if _, statErr := os.Stat(filepath.Join(cfg.DataDir, "master.key")); !os.IsNotExist(statErr) {
		t.Fatalf("拒绝启动时不得生成新密钥")
	}
}

func TestRestartSkipsMigrationAndKeepsState(t *testing.T) {
	cfg := testConfig(t)
	first, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("首次启动: %v", err)
	}
	// 直接写用户、目标与会话，模拟重启前的持久化状态。
	now := time.Now().Unix()
	err = first.store.Tx(context.Background(), func(tx *sql.Tx) error {
		if err := first.store.CreateUserTx(tx, storage.User{
			ID: "u1", Login: "admin", Role: "admin", Enabled: true, Version: 1,
			CreatedAt: now, UpdatedAt: now,
		}, "hash"); err != nil {
			return err
		}
		if err := first.store.CreateTargetTx(tx, storage.Target{
			ID: "t1", Endpoint: "http://umodel.test", Workspace: "ymall-test", Environment: "prod",
			Domain: "aiops", Revision: 1, ExecutionRevision: 1, CreatedAt: now,
		}, []byte(`{"domain":"aiops"}`), []byte(`{"enabled":false}`), "u1", now); err != nil {
			return err
		}
		return first.store.CreateSessionTx(tx, storage.SessionRow{
			TokenHash: "tok-hash", UserID: "u1", CSRFHash: "csrf-hash",
			ExpiresAt: now + 3600, CreatedAt: now,
		})
	})
	if err != nil {
		t.Fatalf("写入持久化状态: %v", err)
	}
	first.Close()

	second, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("重启失败: %v", err)
	}
	defer func() { second.Close() }()
	var logins, targets, sessions int
	if err := second.store.Read().QueryRow("SELECT count(*) FROM users").Scan(&logins); err != nil {
		t.Fatalf("读取 users: %v", err)
	}
	if err := second.store.Read().QueryRow("SELECT count(*) FROM targets").Scan(&targets); err != nil {
		t.Fatalf("读取 targets: %v", err)
	}
	if err := second.store.Read().QueryRow("SELECT count(*) FROM sessions").Scan(&sessions); err != nil {
		t.Fatalf("读取 sessions: %v", err)
	}
	testkit.Expect(t, []int{logins, targets, sessions}, []int{1, 1, 1})
	// 目标修订与配置版本保留。
	target, err := second.store.TargetByID(context.Background(), "t1")
	if err != nil {
		t.Fatalf("读取目标: %v", err)
	}
	testkit.Expect(t, target.Revision, 1)
}

func TestStaticHandlerWhenDistExists(t *testing.T) {
	cfg := testConfig(t)
	dist := t.TempDir()
	cfg.WebDist = dist
	if err := os.WriteFile(filepath.Join(dist, "index.html"),
		[]byte("<html>SPA</html>"), 0o644); err != nil {
		t.Fatalf("写 index.html: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dist, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "assets", "app.js"), []byte("//app"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("启动: %v", err)
	}
	defer func() { a.Close() }()

	// 根路径返回 index.html。
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	testkit.Expect(t, rec.Code, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "SPA") {
		t.Fatalf("根路径应返回 index.html: %s", rec.Body.String())
	}
	// SPA 回退：任意页面导航路径返回 index.html。
	rec = httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/settings/workspace", nil))
	testkit.Expect(t, rec.Code, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "SPA") {
		t.Fatalf("页面导航应回退 index.html")
	}
	// 静态资源按路径服务。
	rec = httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/assets/app.js", nil))
	testkit.Expect(t, rec.Code, http.StatusOK)
	// API 未知路径返回 404 错误信封 JSON（非纯文本）。
	rec = httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/definitely-missing", nil))
	testkit.Expect(t, rec.Code, http.StatusNotFound)
	var envelope struct {
		Code      string `json:"code"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("未知路径应返回 JSON 信封: %v (%s)", err, rec.Body.String())
	}
	testkit.Expect(t, envelope.Code, "NOT_FOUND")
	testkit.Expect(t, envelope.RequestID != "", true)
}

func TestStaticHandlerMissingDistDoesNotFail(t *testing.T) {
	cfg := testConfig(t) // WebDist 指向不存在的目录
	a, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("无静态目录时启动应成功: %v", err)
	}
	defer func() { a.Close() }()
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	testkit.Expect(t, rec.Code, http.StatusNotFound)
}

func TestInitAdminCreatesFirstAdminOnly(t *testing.T) {
	cfg := testConfig(t)
	stdin := strings.NewReader("admin\nadmin-pw-9\nadmin-pw-9\n")
	if err := InitAdmin(context.Background(), cfg, stdin, &bytes.Buffer{}, func() (string, error) {
		return "admin-pw-9", nil
	}); err != nil {
		t.Fatalf("初始化管理员: %v", err)
	}
	// 已有账号后再次初始化被拒绝。
	err := InitAdmin(context.Background(), cfg, strings.NewReader("x\n"), &bytes.Buffer{}, func() (string, error) {
		return "x", nil
	})
	if err == nil {
		t.Fatalf("非空库应拒绝再次初始化")
	}
	if !strings.Contains(err.Error(), "禁止再次初始化") {
		t.Fatalf("错误信息不明确: %v", err)
	}
}

func TestInitAdminPasswordMismatch(t *testing.T) {
	cfg := testConfig(t)
	calls := 0
	err := InitAdmin(context.Background(), cfg,
		strings.NewReader("admin\n"), &bytes.Buffer{}, func() (string, error) {
			calls++
			if calls == 1 {
				return "pw-a", nil
			}
			return "pw-b", nil
		})
	if err == nil {
		t.Fatalf("口令不一致应失败")
	}
}

func TestReadyzFailsBeforeReady(t *testing.T) {
	cfg := testConfig(t)
	a, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("启动: %v", err)
	}
	defer func() { a.Close() }()
	// 手动降级 ready 标记模拟未完成迁移的窗口期。
	a.ready.Store(false)
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	testkit.Expect(t, rec.Code, http.StatusServiceUnavailable)
	testkit.Expect(t, strings.TrimSpace(rec.Body.String()), `{"ok":false}`)
}

// TestRestartRecoversInterruptedRuns：预置 running 孤儿任务后模拟崩溃（绕过
// Runner 停机兜底直接释放），重启时启动恢复把孤儿任务写入终态（sync→unknown，
// collection/trial 的种类映射在 storage 单测覆盖），消除「重启后永久 JOB_BUSY」。
func TestRestartRecoversInterruptedRuns(t *testing.T) {
	cfg := testConfig(t)
	a, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("首次启动: %v", err)
	}
	now := time.Now().Unix()
	err = a.store.Tx(context.Background(), func(tx *sql.Tx) error {
		if err := a.store.CreateUserTx(tx, storage.User{
			ID: "u1", Login: "admin", Role: "admin", Enabled: true, Version: 1,
			CreatedAt: now, UpdatedAt: now,
		}, "hash"); err != nil {
			return err
		}
		if err := a.store.CreateTargetTx(tx, storage.Target{
			ID: "t1", Endpoint: "http://umodel.test", Workspace: "ymall-test", Environment: "prod",
			Domain: "aiops", Revision: 1, ExecutionRevision: 1, CreatedAt: now,
		}, []byte(`{"domain":"aiops"}`), []byte(`{"enabled":false}`), "u1", now); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE targets SET active=1 WHERE id='t1'`); err != nil {
			return err
		}
		// single_job 唯一索引：至多一个活动任务。
		return a.store.InsertRunTx(tx, storage.RunRow{
			ID: "run-sync", TargetID: "t1", Kind: "sync", TriggerType: "manual", ActorID: "u1",
			Revision: 1, ExecutionRevision: 1,
			Context: `{"workspace":"ymall-test","environment":"prod","domain":"aiops","sources":["cmdb"],"batch_size":100}`,
			Status:  "running", Phase: "write", WriteState: "none", Summary: "{}", CreatedAt: now,
		}, nil)
	})
	if err != nil {
		t.Fatalf("预置孤儿任务: %v", err)
	}
	// 模拟崩溃：绕过 Runner 停机兜底（置空 runner）后释放锁并关库。
	a.runner = nil
	a.Close()

	// 重启：启动恢复标记孤儿任务终态，且不再阻塞新任务受理（single_job 释放）。
	second, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("重启: %v", err)
	}
	defer func() { second.Close() }()

	run, err := second.store.RunByID(context.Background(), "t1", "run-sync")
	if err != nil {
		t.Fatalf("读取运行: %v", err)
	}
	// 可能有远端写入不可证伪 → unknown；启动恢复可据此追溯。
	testkit.Expect(t, [2]string{run.Status, run.WriteState}, [2]string{"unknown", "unknown"})
	testkit.Expect(t, run.ErrorCode, "RESTART_INTERRUPTED")
	steps, err := second.store.RunStepList(context.Background(), "run-sync")
	if err != nil {
		t.Fatalf("读取步骤: %v", err)
	}
	if len(steps) != 1 || steps[0].Status != "failed" || !strings.Contains(steps[0].Detail, "进程重启中断") {
		t.Fatalf("应记录中断步骤: %+v", steps)
	}

	// single_job 释放：活动任务查询为空。
	if _, err := second.store.ActiveRun(context.Background()); err == nil {
		t.Fatal("启动恢复后不应再有活动任务")
	}
}
