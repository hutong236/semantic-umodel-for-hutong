// m2_rework_test.go：返工第 1 轮登记的测试缺口补齐——S/test 临时凭据不落库、
// S/preview 只读、trustedProxies 与访问日志字段。
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/auth"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/connectors/cmdb"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/httpclient"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/jobs"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/secret"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage/storagetest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/umodel"
)

// rowCount 统计表行数（测试直接查只读连接）。
func rowCount(t *testing.T, h *harness, query string, args ...any) int {
	t.Helper()
	var n int
	if err := h.store.Read().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("统计行数 %s: %v", query, err)
	}
	return n
}

// TestM2TestConnectionTempCredentials：S/test 用临时凭据只做连接测试——
// credentials 表无新增、响应不含秘密；mock CMDB 不可用时失败响应含定位信息。
func TestM2TestConnectionTempCredentials(t *testing.T) {
	m := newM2(t)
	admin := m.loginAdmin()
	body := func(username, password string) map[string]any {
		return map[string]any{
			"connection": map[string]any{
				"url": m.cmdb.URL(), "auth": "login", "timeout_seconds": 5, "retries": 0,
				"options": map[string]any{
					"login_path": "/api/v1/auth/login", "token_path": "data.token",
					"page_size": 40, "max_pages": 10,
				},
			},
			"credentials": map[string]any{"username": username, "password": password},
		}
	}
	post := func(in map[string]any) *response {
		return m.request("POST", "/api/v1/targets/"+m.target+"/sources/cmdb/test",
			admin.token, admin.csrf, "", in)
	}

	credsBefore := rowCount(t, m.harness, "SELECT COUNT(*) FROM credentials")
	resp := post(body("temp-svc", "temp-pass-123"))
	testkit.Expect(t, resp.Code, 200)
	testkit.Expect(t, resp.boolField("ok"), true)
	testkit.Expect(t, rowCount(t, m.harness, "SELECT COUNT(*) FROM credentials"), credsBefore)
	requireNoSecret(t, mustJSON(resp.Body), "temp-pass-123")

	// mock CMDB 不可用：连接失败响应仍 200（check 语义），ok=false 且带定位信息。
	m.cmdb.Close()
	resp2 := post(body("temp-svc", "temp-pass-456"))
	testkit.Expect(t, resp2.Code, 200)
	testkit.Expect(t, resp2.boolField("ok"), false)
	issues, _ := resp2.Body["issues"].([]any)
	if len(issues) == 0 {
		t.Fatalf("失败响应应包含问题清单: %v", resp2.Body)
	}
	var message string
	for _, raw := range issues {
		issue, _ := raw.(map[string]any)
		if code, _ := issue["code"].(string); code == "CONNECTION_FAILED" {
			message, _ = issue["message"].(string)
		}
	}
	if !strings.Contains(message, m.cmdb.URL()) {
		t.Fatalf("失败信息应含定位地址 %s: %q", m.cmdb.URL(), message)
	}
	requireNoSecret(t, mustJSON(resp2.Body), "temp-pass-456")
}

// TestM2PreviewReadOnly：S/preview 是纯只读预览——config_versions/snapshots
// 不新增行；返回 ≤20 个例子；写法问题的原因随 issues 返回。
func TestM2PreviewReadOnly(t *testing.T) {
	m := newM2(t)
	m.collect()
	admin := m.loginAdmin()
	snapResp := m.request("GET", "/api/v1/targets/"+m.target+"/sources/cmdb/snapshot", admin.token, "", "", nil)
	snapshotID := snapResp.str("id")
	designer := m.loginRole("designer", "designer-pw")

	// 草稿 mapping：默认规则但 version 字段路径写错，应产生原因（warning）。
	draft := defaultMappingPayload()
	fields := draft["fields"].(map[string]any)
	fields["application"].([]map[string]any)[5]["paths"] = []string{"version_unknown_field"}

	configsBefore := rowCount(t, m.harness, "SELECT COUNT(*) FROM config_versions WHERE target_id = ?", m.target)
	snapshotsBefore := rowCount(t, m.harness, "SELECT COUNT(*) FROM snapshots WHERE target_id = ?", m.target)

	resp := m.request("POST", "/api/v1/targets/"+m.target+"/sources/cmdb/preview",
		designer.token, designer.csrf, "", map[string]any{
			"snapshot_id": snapshotID,
			"selection":   map[string]any{"include_device_ids": []int{54, 59, 60, 55, 56, 57, 58}},
			"mapping":     draft,
		})
	testkit.Expect(t, resp.Code, 200)

	// 只读：行数不变。
	testkit.Expect(t, rowCount(t, m.harness, "SELECT COUNT(*) FROM config_versions WHERE target_id = ?", m.target), configsBefore)
	testkit.Expect(t, rowCount(t, m.harness, "SELECT COUNT(*) FROM snapshots WHERE target_id = ?", m.target), snapshotsBefore)

	// ≤20 例：examples 与 counts.entities 一致且不超上限。
	examples, _ := resp.Body["examples"].([]any)
	if len(examples) > 20 {
		t.Fatalf("examples 应不超过 20: %d", len(examples))
	}
	counts, _ := resp.Body["counts"].(map[string]any)
	entities := int(toFloat(counts["entities"]))
	testkit.Expect(t, len(examples), entities)
	if entities < 1 {
		t.Fatalf("应有候选例子: %v", resp.Body)
	}
	// 原因：路径写法问题以 warning 返回。
	issues, _ := resp.Body["issues"].([]any)
	if int(toFloat(counts["warnings"])) < 1 || len(issues) == 0 {
		t.Fatalf("写法错误应有原因: counts=%v issues=%v", counts, issues)
	}
	foundReason := false
	for _, raw := range issues {
		issue, _ := raw.(map[string]any)
		if lvl, _ := issue["level"].(string); lvl == "warning" && strings.Contains(issueString(issue["message"]), "version_unknown_field") {
			foundReason = true
		}
	}
	if !foundReason {
		t.Fatalf("原因应指明错误路径: %v", issues)
	}
}

func issueString(v any) string {
	s, _ := v.(string)
	return s
}

func toFloat(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

// ---------------------------------------------------------------- 访问日志

// TestAccessLogRecordsRequestIDAndRunID：访问日志含 request_id；任务型请求
// （POST collections）一并记录 run_id。
func TestAccessLogRecordsRequestIDAndRunID(t *testing.T) {
	m := newM2(t)
	var buf bytes.Buffer
	runner := &jobs.Runner{
		Store: m.store, Secrets: m.secret(),
		Connectors: map[string]domain.Connector{"cmdb": cmdb.New(httpclient.New(5*time.Second, 0))},
		Reader:     &model.Reader{HTTP: httpclient.New(5*time.Second, 0), Store: m.store, Now: func() time.Time { return m2Now }},
		Writer:     &umodel.Writer{HTTP: httpclient.New(5*time.Second, 0), Now: func() time.Time { return m2Now }},
		Now:        func() time.Time { return m2Now },
	}
	m.handler = NewRouter(Dependencies{
		Store: m.store, Secret: m.secret(), Sessions: m.sessions(),
		Limiter: m.limiter(), Audit: m.auditLog,
		Now:    func() time.Time { return m.now },
		Runner: runner,
		Logger: slog.New(slog.NewJSONHandler(&buf, nil)),
	})
	// 受理后异步执行：测试结束前停掉执行器，保证无残留 goroutine 访问存储与模拟服务。
	m.t.Cleanup(runner.Shutdown)

	runID := m.collect()

	var requestID, loggedRunID string
	for _, line := range strings.Split(buf.String(), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		if entry["msg"] != "request" || !strings.HasSuffix(issueString(entry["path"]), "/collections") {
			continue
		}
		requestID = issueString(entry["request_id"])
		loggedRunID = issueString(entry["run_id"])
	}
	if requestID == "" {
		t.Fatalf("访问日志应含 request_id: %s", buf.String())
	}
	if loggedRunID != runID {
		t.Fatalf("访问日志 run_id 应为受理的运行 %s: %s", runID, buf.String())
	}
}

// ---------------------------------------------------------------- 可信代理

// newProxyRouter 组装只带会话与限速的路由（可信代理参数可注入）。
func newProxyRouter(t *testing.T, proxies []string) http.Handler {
	t.Helper()
	store := storagetest.MustOpen(t, "proxies.db")
	key, err := secret.Load(context.Background(), t.TempDir(), "", false)
	if err != nil {
		t.Fatalf("加载密钥: %v", err)
	}
	hasher := auth.NewPasswordHasher()
	limiter := auth.NewLimiter(auth.DefaultLimiterPolicy())
	now := time.Unix(1_800_000_000, 0).UTC()
	if err := store.CreateUser(context.Background(), storage.User{
		ID: "u-admin", Login: "admin", Role: "admin", Enabled: true, Version: 1,
		CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}, hasher.Hash("admin-pw")); err != nil {
		t.Fatalf("预置账号: %v", err)
	}
	return NewRouter(Dependencies{
		Store: store, Secret: key,
		Sessions:       auth.NewSessions(store, hasher, auth.SessionTTL, limiter),
		Limiter:        auth.NewLimiter(auth.DefaultLimiterPolicy()),
		Audit:          audit.NewRecorder(store, func() time.Time { return now }),
		Now:            func() time.Time { return now },
		TrustedProxies: proxies,
	})
}

// TestTrustedProxiesClientIP：默认不信任任何代理时 XFF 不影响来源 IP 判定
// （同对端累计限速）；SYNC_TRUSTED_PROXIES 注入后按对端是否可信决定是否采信 XFF。
func TestTrustedProxiesClientIP(t *testing.T) {
	attempt := func(handler http.Handler, xff string) int {
		req := httptest.NewRequest("POST", "/api/v1/session",
			strings.NewReader(`{"login":"admin","password":"wrong"}`))
		req.RemoteAddr = "9.9.9.9:40000"
		req.Header.Set("Content-Type", "application/json")
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	// 场景一：不信任任何代理——对端 9.9.9.9 累计失败，第 4 次 429。
	noTrust := newProxyRouter(t, nil)
	testkit.Expect(t, attempt(noTrust, "10.0.0.1"), http.StatusUnauthorized)
	testkit.Expect(t, attempt(noTrust, "10.0.0.2"), http.StatusUnauthorized)
	testkit.Expect(t, attempt(noTrust, "10.0.0.3"), http.StatusUnauthorized)
	testkit.Expect(t, attempt(noTrust, "10.0.0.4"), http.StatusTooManyRequests)

	// 场景二：信任 9.9.9.9——不同 XFF 各自计数，新来源仍放行。
	trust := newProxyRouter(t, []string{"9.9.9.9"})
	testkit.Expect(t, attempt(trust, "10.1.0.1"), http.StatusUnauthorized)
	testkit.Expect(t, attempt(trust, "10.1.0.2"), http.StatusUnauthorized)
	testkit.Expect(t, attempt(trust, "10.1.0.3"), http.StatusUnauthorized)
	testkit.Expect(t, attempt(trust, "10.1.0.4"), http.StatusUnauthorized)
	// 同一 XFF 重复失败到阈值 → 429。
	testkit.Expect(t, attempt(trust, "10.1.0.5"), http.StatusUnauthorized)
	testkit.Expect(t, attempt(trust, "10.1.0.5"), http.StatusUnauthorized)
	testkit.Expect(t, attempt(trust, "10.1.0.5"), http.StatusUnauthorized)
	testkit.Expect(t, attempt(trust, "10.1.0.5"), http.StatusTooManyRequests)
}
