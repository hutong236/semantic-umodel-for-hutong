package httpclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestGetRetriesReads(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`ok`))
	}))
	defer srv.Close()
	c := New(time.Second, 3)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	res, err := c.Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !res.OK() || string(res.Body) != "ok" {
		t.Fatalf("结果异常: %d %s", res.Status, res.Body)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("期望重试到第 3 次成功，实际调用 %d 次", got)
	}
}

func TestPostNeverRetries(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := New(time.Second, 5)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	res, err := c.Post(context.Background(), srv.URL, nil, []byte(`{}`))
	if err != nil {
		t.Fatalf("Post 不应因 5xx 报错（写不可重试）: %v", err)
	}
	if res.Status != http.StatusInternalServerError {
		t.Fatalf("状态码: %d", res.Status)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("写请求必须只发送一次，实际 %d 次", got)
	}
}

func TestGetExhaustsRetries(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := New(time.Second, 2)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	_, err := c.Get(context.Background(), srv.URL, nil)
	if err == nil {
		t.Fatal("重试耗尽应返回最后一次状态对应的错误")
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("1+2 次调用，实际 %d", got)
	}
}

func TestRespectsCancellation(t *testing.T) {
	released := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-released
	}))
	defer srv.Close()
	defer close(released)
	ctx, cancel := context.WithCancel(context.Background())
	c := New(time.Second, 0)
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	_, err := c.Get(ctx, srv.URL, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("应透传取消错误，实际 %v", err)
	}
}
