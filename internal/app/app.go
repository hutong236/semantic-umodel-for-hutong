// Package app 装配运行时：启动顺序 = 数据目录排他锁 → 主密钥 → 迁移 → 就绪 →
// 开放业务 API（docs/development/01-architecture.md 第 1 节）。SYNC_* 部署参数
// 只在 cmd/server 入口读取并注入本包；业务包不访问环境变量。
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/api"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/auth"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/connectors/cmdb"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/httpclient"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/jobs"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/secret"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/umodel"
)

// lockFileName 是数据目录排他锁文件名。
const lockFileName = "platform.lock"

// ErrDataDirBusy 表示第二实例无法取得排他锁。
var ErrDataDirBusy = errors.New("app: 数据目录被其他实例占用")

// Config 是入口注入的部署配置。
type Config struct {
	Listen        string
	DataDir       string
	MasterKeyFile string
	LogLevel      string
	WebDist       string
	// TrustedProxies 是可信代理网段列表（SYNC_TRUSTED_PROXIES，逗号分隔 CIDR 或 IP）。
	// 空切片维持“不信任任何代理”的默认。
	TrustedProxies []string
}

// App 持有全部运行时组件。
type App struct {
	cfg      Config
	logger   *slog.Logger
	store    *storage.Store
	secret   *secret.Manager
	sessions *auth.Sessions
	limiter  *auth.Limiter
	auditLog *audit.Recorder
	runner   *jobs.Runner
	handler  http.Handler
	lockFile *os.File
	ready    atomic.Bool
}

// Start 执行启动顺序并返回就绪的应用；失败时清理已持有资源。
func Start(ctx context.Context, cfg Config) (*App, error) {
	logger := newLogger(cfg.LogLevel)
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("app: 创建数据目录 %s: %w", cfg.DataDir, err)
	}
	lockFile, err := lockDataDir(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	app := &App{cfg: cfg, logger: logger, lockFile: lockFile}
	release := func() {
		_ = unlockDataDir(lockFile)
	}

	// 2. 主密钥：先探测库版本判断“已有数据”。
	version, err := storage.ProbeUserVersion(ctx, filepath.Join(cfg.DataDir, "platform.db"))
	if err != nil {
		release()
		return nil, err
	}
	key, err := secret.Load(ctx, cfg.DataDir, cfg.MasterKeyFile, version >= 1)
	if err != nil {
		release()
		return nil, err
	}
	app.secret = key

	// 3. 迁移与连接池。
	store, err := storage.Open(ctx, filepath.Join(cfg.DataDir, "platform.db"))
	if err != nil {
		release()
		return nil, err
	}
	app.store = store

	// 3.5 启动恢复：上次进程中断留下的孤儿 queued/running 任务写入终态
	// （sync→unknown、collection/trial→failed），消除「重启后永久 JOB_BUSY」。
	aborted, err := store.AbortActiveRuns(ctx, "RESTART_INTERRUPTED", "进程重启中断", time.Now().Unix())
	if err != nil {
		release()
		_ = store.Close()
		return nil, fmt.Errorf("app: 启动恢复孤儿任务: %w", err)
	}
	for _, id := range aborted {
		logger.Warn("启动恢复：中断任务已标记终态", "run_id", id)
	}

	// 4. 会话、限速、审计与路由；迁移与密钥就绪后开放业务 API。
	hasher := auth.NewPasswordHasher()
	app.limiter = auth.NewLimiter(auth.DefaultLimiterPolicy())
	app.sessions = auth.NewSessions(store, hasher, auth.SessionTTL, app.limiter)
	app.auditLog = audit.NewRecorder(store, time.Now)
	app.runner = app.buildRunner()
	app.handler = app.buildHandler()

	if err := store.Health(ctx); err != nil {
		release()
		_ = store.Close()
		return nil, err
	}
	app.ready.Store(true)
	logger.Info("服务就绪", "listen", cfg.Listen, "data_dir", cfg.DataDir)
	return app, nil
}

// buildHandler 组装健康探针、业务 API 与静态资源。
func (a *App) buildHandler() http.Handler {
	root := http.NewServeMux()
	root.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeHealthJSON(w, http.StatusOK, true)
	})
	root.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := a.readiness(r.Context()); err != nil {
			a.logger.Warn("就绪检查失败", "err", err)
			writeHealthJSON(w, http.StatusServiceUnavailable, false)
			return
		}
		writeHealthJSON(w, http.StatusOK, true)
	})
	root.Handle("/api/", api.NewRouter(api.Dependencies{
		Store:          a.store,
		Secret:         a.secret,
		Sessions:       a.sessions,
		Limiter:        a.limiter,
		Audit:          a.auditLog,
		Logger:         a.logger,
		TrustedProxies: a.cfg.TrustedProxies,
		Runner:         a.runner,
		Now:            time.Now,
	}))
	root.Handle("/", a.staticHandler())
	return root
}

// buildRunner 组装统一任务运行器：来源连接器、模型读取与 uModel 写入协议
// 适配（超时与重试按全局设置默认值；任务层按来源注入凭据）。
func (a *App) buildRunner() *jobs.Runner {
	// HTTP 客户端超时使用来源连接配置的默认上限；读取重试按来源连接配置。
	client := httpclient.New(httpclient.DefaultTimeout, httpclient.DefaultRetries)
	reader := &model.Reader{HTTP: client, Store: a.store, Now: time.Now}
	writer := &umodel.Writer{HTTP: client, Now: time.Now}
	return &jobs.Runner{
		Store:   a.store,
		Secrets: a.secret,
		Connectors: map[string]domain.Connector{
			domain.SourceCMDB: cmdb.New(client),
		},
		Reader: reader,
		Writer: writer,
		Now:    time.Now,
		Logger: a.logger,
	}
}

// readiness 检查迁移、密钥与数据库可用性；不触发任何远端请求。
func (a *App) readiness(ctx context.Context) error {
	if !a.ready.Load() {
		return errors.New("启动未完成")
	}
	if a.secret == nil {
		return errors.New("主密钥未加载")
	}
	return a.store.Health(ctx)
}

func writeHealthJSON(w http.ResponseWriter, status int, ok bool) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"ok":` + boolText(ok) + "}\n"))
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// staticHandler 在 web/dist 存在时服务静态资源并做 SPA 回退；不存在时不报错。
func (a *App) staticHandler() http.Handler {
	dir := a.cfg.WebDist
	if dir == "" {
		return http.NotFoundHandler()
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		a.logger.Info("静态资源目录不存在，跳过静态服务", "dir", dir)
		return http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/" || !strings.Contains(filepath.Base(path), ".") {
			// 页面导航回退到 index.html（SPA）。
			serveFileIfExists(w, r, dir, "index.html")
			return
		}
		serveFileIfExists(w, r, dir, path)
	})
}

func serveFileIfExists(w http.ResponseWriter, r *http.Request, dir, rel string) {
	target := filepath.Join(dir, filepath.Clean("/"+rel))
	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, target)
}

// Handler 返回根 HTTP 处理器（测试与 Run 共用）。
func (a *App) Handler() http.Handler { return a.handler }

// Logger 暴露应用日志器。
func (a *App) Logger() *slog.Logger { return a.logger }

// Run 监听并服务；ctx 取消或信号触发时优雅停机。
func (a *App) Run(ctx context.Context, listen string) error {
	server := &http.Server{Addr: listen, Handler: a.handler}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return fmt.Errorf("app: 监听 %s: %w", listen, err)
	}
	a.logger.Info("开始提供服务", "addr", listen)
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(ln) }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
		// 停机兜底：未完成任务标记终态并等待执行 goroutine 退出（Runner.Shutdown 幂等）。
		if a.runner != nil {
			a.runner.Shutdown()
		}
		return nil
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// Close 释放连接池并释放排他锁。
func (a *App) Close() {
	a.ready.Store(false)
	if a.runner != nil {
		a.runner.Shutdown()
	}
	if a.store != nil {
		_ = a.store.Close()
	}
	if a.lockFile != nil {
		_ = unlockDataDir(a.lockFile)
	}
}

// lockDataDir 以非阻塞排他文件锁保证单实例。
func lockDataDir(dataDir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dataDir, lockFileName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("app: 打开排他锁文件: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%w (%s/%s): %v", ErrDataDirBusy, dataDir, lockFileName, err)
	}
	return f, nil
}

func unlockDataDir(f *os.File) error {
	if f == nil {
		return nil
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return f.Close()
}

// newLogger 按部署参数构造 slog。
func newLogger(level string) *slog.Logger {
	lvl := slog.LevelInfo
	switch strings.ToLower(level) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))
}

// InitAdmin 一次性初始化首个管理员：取得锁、加载/生成密钥、迁移空库后，
// 从 stdin 读取登录名与口令，users 非空即拒绝。口令不进 argv、不进日志。
// passwordReader 由入口注入（交互式终端用 term.ReadPassword 关闭回显；
// 测试可注入固定读取器）。
func InitAdmin(ctx context.Context, cfg Config, stdin io.Reader, stdout io.Writer,
	passwordReader func() (string, error)) error {
	app, err := Start(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { app.Close() }()

	var n int
	if err := app.store.Read().QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
		return fmt.Errorf("app: 读取账号数: %w", err)
	}
	if n > 0 {
		return errors.New("app: 已存在账号，禁止再次初始化管理员")
	}

	login, err := readLine(stdin, stdout, "登录名: ")
	if err != nil {
		return err
	}
	login = strings.TrimSpace(login)
	if login == "" {
		return errors.New("app: 登录名不能为空")
	}
	_, _ = stdout.Write([]byte("口令: "))
	password, err := passwordReader()
	if err != nil {
		return fmt.Errorf("app: 读取口令: %w", err)
	}
	_, _ = stdout.Write([]byte("\n确认口令: "))
	confirm, err := passwordReader()
	if err != nil {
		return fmt.Errorf("app: 读取口令: %w", err)
	}
	_, _ = stdout.Write([]byte("\n"))
	if password == "" || password != confirm {
		return errors.New("app: 口令为空或两次输入不一致")
	}

	hash := auth.NewPasswordHasher().Hash(password)
	now := time.Now().Unix()
	err = app.store.Tx(ctx, func(tx *sql.Tx) error {
		return app.store.CreateUserTx(tx, storage.User{
			ID:        domain.NewID(),
			Login:     login,
			Role:      "admin",
			Enabled:   true,
			Version:   1,
			CreatedAt: now,
			UpdatedAt: now,
		}, hash)
	})
	if err != nil {
		return err
	}
	_ = app.auditLog.Record(ctx, audit.Entry{
		RequestID: "init-admin",
		Action:    audit.ActionInitAdminCreate,
		Resource:  "users",
		Outcome:   audit.OutcomeSuccess,
		Detail:    map[string]any{"login": login},
	})
	_, _ = stdout.Write([]byte("管理员已创建，可启动服务登录。\n"))
	return nil
}

// readLine 从 stdin 读取一行。
func readLine(stdin io.Reader, stdout io.Writer, prompt string) (string, error) {
	_, _ = stdout.Write([]byte(prompt))
	line := make([]byte, 0, 128)
	single := make([]byte, 1)
	for {
		n, err := stdin.Read(single[:])
		if n > 0 {
			if single[0] == '\n' || single[0] == '\r' {
				break
			}
			line = append(line, single[0])
			if len(line) > 128 {
				return "", errors.New("app: 输入过长")
			}
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) > 0 {
				break
			}
			return "", fmt.Errorf("app: 读取输入: %w", err)
		}
	}
	return string(line), nil
}
