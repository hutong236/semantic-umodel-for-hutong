// Package httpclient 提供来源连接器与 uModel 客户端共用的 HTTP 访问：
// 超时有上限、可重试分类（读请求可重试、写请求不可）、尊重取消信号。
// 参考 docs/development/01-architecture.md 第 3 节：配置默认单请求 20 秒，
// 可重试读取最多 3 次，退避加抖动。
package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"time"
)

// 默认部署参数（与产品默认值一致，可被来源连接配置覆盖）。
const (
	DefaultTimeout = 20 * time.Second
	DefaultRetries = 3
	maxRetryDelay  = 2 * time.Second
)

// Client 是带超时与读取重试的 HTTP 客户端。
type Client struct {
	hc      *http.Client
	retries int
	// sleep 注入用于测试退避；nil 时用 time.Sleep。
	sleep func(context.Context, time.Duration) error
}

// New 构造客户端：timeout 是单请求上限，retries 是可重试读请求的最大重试次数。
func New(timeout time.Duration, retries int) *Client {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if retries < 0 {
		retries = 0
	}
	return &Client{
		hc: &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment,
				DialContext: (&net.Dialer{
					Timeout:   timeout,
					KeepAlive: 30 * time.Second,
				}).DialContext,
				MaxIdleConns:        20,
				IdleConnTimeout:     60 * time.Second,
				TLSHandshakeTimeout: timeout,
			},
		},
		retries: retries,
	}
}

// Result 是一次 HTTP 调用的结果。
type Result struct {
	Status int
	Body   []byte
}

// OK 报告状态码是否 2xx。
func (r Result) OK() bool { return r.Status >= 200 && r.Status < 300 }

// Get 执行只读请求：网络错误与 429/5xx 按退避重试至 retries 次；写请求用 Post。
func (c *Client) Get(ctx context.Context, url string, headers map[string]string) (Result, error) {
	return c.do(ctx, http.MethodGet, url, headers, nil)
}

// Post 执行写入请求：不自动重试（写不可重试），尊重取消与超时。
func (c *Client) Post(ctx context.Context, url string, headers map[string]string, body []byte) (Result, error) {
	return c.do(ctx, http.MethodPost, url, headers, body)
}

// PostJSON 序列化 body 为 JSON 后 POST。
func (c *Client) PostJSON(ctx context.Context, url string, headers map[string]string, body any) (Result, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return Result{}, fmt.Errorf("httpclient: 序列化请求体: %w", err)
	}
	if headers == nil {
		headers = map[string]string{}
	}
	if headers["Content-Type"] == "" {
		headers["Content-Type"] = "application/json"
	}
	return c.do(ctx, http.MethodPost, url, headers, raw)
}

// retryable 报告状态码/错误是否可重试（只读语义）。
func retryable(status int, err error) bool {
	if err != nil {
		return true // 网络层故障：连接拒绝、超时、上下文取消以外按重试处理
	}
	return status == http.StatusTooManyRequests || status >= 500
}

func (c *Client) do(ctx context.Context, method, url string, headers map[string]string, body []byte) (Result, error) {
	attempts := 1 + c.retries
	if method != http.MethodGet && method != http.MethodHead {
		attempts = 1 // 写请求不可重试
	}
	var lastErr error
	var last Result
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			delay := backoff(attempt)
			if err := c.wait(ctx, delay); err != nil {
				return Result{}, err
			}
		}
		result, err := c.once(ctx, method, url, headers, body)
		if err == nil && !retryable(result.Status, nil) {
			return result, nil
		}
		lastErr, last = err, result
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
	}
	if lastErr != nil {
		return Result{}, fmt.Errorf("httpclient: %s %s: %w", method, url, lastErr)
	}
	// 只读路径重试耗尽仍收到可重试状态：显式报错，避免调用方把 5xx 当业务响应。
	// 写路径单次发送：5xx 是服务端的明确答复，原样返回由调用方判定。
	if attempts > 1 && retryable(last.Status, nil) {
		return Result{}, fmt.Errorf("httpclient: %s %s: 重试 %d 次后仍失败 (status=%d)", method, url, c.retries, last.Status)
	}
	return last, nil
}

func (c *Client) once(ctx context.Context, method, url string, headers map[string]string, body []byte) (Result, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return Result{}, fmt.Errorf("httpclient: 构造请求: %w", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return Result{}, err // 保留原始错误供 errors.Is 判断（含 context.Canceled）
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return Result{}, fmt.Errorf("httpclient: 读取响应: %w", err)
	}
	return Result{Status: resp.StatusCode, Body: payload}, nil
}

func (c *Client) wait(ctx context.Context, d time.Duration) error {
	if c.sleep != nil {
		return c.sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// backoff 计算第 attempt 次（从 1 起）重试的退避：指数增长加抖动，封顶 2 秒。
func backoff(attempt int) time.Duration {
	base := time.Duration(1<<uint(min(attempt-1, 4))) * 200 * time.Millisecond
	jitter := time.Duration(rand.Int64N(int64(base / 2)))
	return min(base+jitter, maxRetryDelay)
}
