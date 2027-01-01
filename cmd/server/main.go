// Command server 是平台进程入口：唯一读取 SYNC_* 环境变量的位置，
// 并提供 -init-admin 一次性管理员初始化。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/term"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/app"
)

func main() {
	initAdmin := flag.Bool("init-admin", false, "一次性初始化首个管理员账号（交互式，仅空库可用）")
	flag.Parse()

	cfg := app.Config{
		Listen:        envOr("SYNC_LISTEN", "0.0.0.0:8080"),
		DataDir:       envOr("SYNC_DATA_DIR", "/data"),
		MasterKeyFile: os.Getenv("SYNC_MASTER_KEY_FILE"),
		LogLevel:      envOr("SYNC_LOG_LEVEL", "info"),
		WebDist:       envOr("SYNC_WEB_DIST", "web/dist"),
	}
	if *initAdmin {
		if err := app.InitAdmin(context.Background(), cfg, os.Stdin, os.Stdout, ttyPasswordReader); err != nil {
			fmt.Fprintln(os.Stderr, "init-admin 失败:", err)
			os.Exit(1)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	a, err := app.Start(ctx, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "启动失败:", err)
		os.Exit(1)
	}
	defer func() { a.Close() }()
	if err := a.Run(ctx, cfg.Listen); err != nil {
		a.Logger().Error("服务退出", "err", err)
		os.Exit(1)
	}
	a.Logger().Info("服务已停止")
}

// envOr 读取部署参数；仅本入口允许访问环境变量。
func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// ttyPasswordReader 在交互式终端关闭回显读取口令；非终端回退普通读取。
func ttyPasswordReader() (string, error) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		raw, err := term.ReadPassword(int(os.Stdin.Fd()))
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	return readStdinLine(os.Stdin)
}

func readStdinLine(r io.Reader) (string, error) {
	var out []byte
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if buf[0] == '\n' || buf[0] == '\r' {
				return string(out), nil
			}
			out = append(out, buf[0])
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(out) > 0 {
				return string(out), nil
			}
			return "", err
		}
	}
}
