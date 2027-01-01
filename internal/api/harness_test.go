package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/auth"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/secret"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage/storagetest"
)

// harness 组装完整路由与已迁移存储，提供登录辅助与原始 HTTP 请求入口。
type harness struct {
	t         *testing.T
	handler   http.Handler
	store     *storage.Store
	auditLog  *audit.Recorder
	secretM   *secret.Manager
	sessionsM *auth.Sessions
	limiterM  *auth.Limiter
	now       time.Time
}

// secret/sessions/limiter 供 M2 测试重新装配路由使用。
func (h *harness) secret() *secret.Manager  { return h.secretM }
func (h *harness) sessions() *auth.Sessions { return h.sessionsM }
func (h *harness) limiter() *auth.Limiter   { return h.limiterM }

func newHarness(t *testing.T) *harness {
	t.Helper()
	store := storagetest.MustOpen(t, "api.db")
	dir := t.TempDir()
	key, err := secret.Load(context.Background(), dir, "", false)
	if err != nil {
		t.Fatalf("加载密钥: %v", err)
	}
	hasher := auth.NewPasswordHasher()
	limiterM := auth.NewLimiter(auth.DefaultLimiterPolicy())
	sessions := auth.NewSessions(store, hasher, auth.SessionTTL, limiterM)
	h := &harness{t: t, store: store, now: time.Unix(1_800_000_000, 0).UTC(), secretM: key, sessionsM: sessions, limiterM: limiterM}
	h.auditLog = audit.NewRecorder(store, func() time.Time { return h.now })
	deps := Dependencies{
		Store:    store,
		Secret:   key,
		Sessions: sessions,
		Limiter:  auth.NewLimiter(auth.DefaultLimiterPolicy()),
		Audit:    h.auditLog,
		Now:      func() time.Time { return h.now },
	}
	h.handler = NewRouter(deps)
	h.seedUser("u-admin", "admin", "admin", "admin-pw")
	h.seedUser("u-viewer", "viewer1", "viewer", "viewer-pw")
	return h
}

func (h *harness) seedUser(id, login, role, password string) {
	h.t.Helper()
	hasher := auth.NewPasswordHasher()
	err := h.store.CreateUser(context.Background(), storage.User{
		ID: id, Login: login, Role: role, Enabled: true, Version: 1,
		CreatedAt: h.now.Unix(), UpdatedAt: h.now.Unix(),
	}, hasher.Hash(password))
	if err != nil {
		h.t.Fatalf("预置账号 %s: %v", login, err)
	}
}

// response 是一次请求的完整结果。
type response struct {
	Code   int
	Header http.Header
	Body   map[string]any
}

func (r *response) str(key string) string {
	if v, ok := r.Body[key].(string); ok {
		return v
	}
	return ""
}

func (r *response) boolField(key string) bool {
	if v, ok := r.Body[key].(bool); ok {
		return v
	}
	return false
}

func (r *response) num(key string) int {
	if v, ok := r.Body[key].(float64); ok {
		return int(v)
	}
	return 0
}

// request 发起 JSON 请求；token 为会话 Cookie 值，csrf 为 X-CSRF-Token，ifMatch 为 If-Match。
func (h *harness) request(method, path, token, csrf, ifMatch string, body any) *response {
	req := h.newRequest(method, path, token, csrf, ifMatch, body)
	return h.rawRequest(req)
}

// newRequest 构造 JSON 请求（用例需携带额外头时使用）。
func (h *harness) newRequest(method, path, token, csrf, ifMatch string, body any) *http.Request {
	h.t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("序列化请求体: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookie, Value: token})
	}
	if csrf != "" {
		req.Header.Set(csrfHeader, csrf)
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	return req
}

// withHeaders 构造带额外条件头的请求。
func (h *harness) withHeaders(method, path string, s *session, ifMatch string, extra map[string]string, body any) *http.Request {
	req := h.newRequest(method, path, s.token, s.csrf, ifMatch, body)
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	return req
}

// rawRequest 发起已构造好的请求并解析 JSON 响应（用例需携带额外头时使用）。
func (h *harness) rawRequest(req *http.Request) *response {
	h.t.Helper()
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	resp := &response{Code: rec.Code, Header: rec.Header(), Body: map[string]any{}}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &resp.Body); err != nil {
			resp.Body = map[string]any{"_raw": rec.Body.String()}
		}
	}
	return resp
}

// session 是一次成功登录得到的会话材料。
type session struct {
	token string
	csrf  string
}

func (h *harness) login(login, password string) (*session, *response) {
	resp := h.request("POST", "/api/v1/session", "", "", "", loginInput{Login: login, Password: password})
	if resp.Code != http.StatusOK {
		return nil, resp
	}
	// 从 Set-Cookie 头取令牌（测试客户端不维护 Cookie 罐）。
	cookies := resp.Header.Values("Set-Cookie")
	for _, raw := range cookies {
		if value, ok := parseCookieValue(raw, SessionCookie); ok {
			return &session{token: value, csrf: resp.str("csrf_token")}, resp
		}
	}
	h.t.Fatalf("登录响应缺少 Set-Cookie: %v", cookies)
	return nil, resp
}

func parseCookieValue(raw, name string) (string, bool) {
	part := raw
	for len(part) > 0 {
		idx := bytes.IndexByte([]byte(part), ';')
		pair := part
		if idx >= 0 {
			pair, part = part[:idx], part[idx+1:]
		} else {
			part = ""
		}
		pair = trimSpace(pair)
		if key, value, ok := cutPair(pair); ok && key == name {
			return value, true
		}
	}
	return "", false
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

func cutPair(pair string) (string, string, bool) {
	idx := bytes.IndexByte([]byte(pair), '=')
	if idx < 0 {
		return "", "", false
	}
	return pair[:idx], pair[idx+1:], true
}

// admin 登录便捷方法。
func (h *harness) loginAdmin() *session {
	h.t.Helper()
	s, resp := h.login("admin", "admin-pw")
	if s == nil {
		h.t.Fatalf("admin 登录失败: %v", resp.Body)
	}
	return s
}

func (h *harness) loginViewer() *session {
	h.t.Helper()
	s, resp := h.login("viewer1", "viewer-pw")
	if s == nil {
		h.t.Fatalf("viewer 登录失败: %v", resp.Body)
	}
	return s
}

// createTarget 登记并返回目标 ID 与 ETag。
func (h *harness) createTarget(s *session, workspace, environment string, formal bool) (string, string, *response) {
	h.t.Helper()
	resp := h.request("POST", "/api/v1/targets", s.token, s.csrf, "", TargetCreateInput{
		Endpoint:    "http://umodel.test",
		Workspace:   workspace,
		Environment: environment,
		Domain:      "aiops",
		Formal:      formal,
	})
	if resp.Code != http.StatusCreated {
		h.t.Fatalf("创建目标 %s 失败: %d %v", workspace, resp.Code, resp.Body)
	}
	return resp.str("id"), resp.Header.Get("ETag"), resp
}

// activate 激活目标并断言成功。
func (h *harness) activate(s *session, targetID, etag string) *response {
	h.t.Helper()
	resp := h.request("POST", "/api/v1/targets/"+targetID+"/activate", s.token, s.csrf, etag,
		ActivateTargetInput{ConfirmWorkspace: h.workspaceOf(targetID)})
	if resp.Code != http.StatusOK {
		h.t.Fatalf("激活目标 %s 失败: %d %v", targetID, resp.Code, resp.Body)
	}
	return resp
}

func (h *harness) workspaceOf(targetID string) string {
	h.t.Helper()
	target, err := h.store.TargetByID(context.Background(), targetID)
	if err != nil {
		h.t.Fatalf("读取目标 %s: %v", targetID, err)
	}
	return target.Workspace
}

// requireNoSecret 断言 JSON 输出不含敏感串（脱敏检查）。
func requireNoSecret(t *testing.T, raw []byte, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if bytes.Contains(raw, []byte(s)) {
			t.Fatalf("输出泄漏敏感串 %q: %s", s, raw)
		}
	}
}
