package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/auth"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// TestLoginFlow 覆盖登录成功、Cookie 属性、会话查询与登出。
func TestLoginFlow(t *testing.T) {
	h := newHarness(t)
	s, resp := h.login("admin", "admin-pw")
	if s == nil {
		t.Fatalf("登录失败: %v", resp.Body)
	}
	// Cookie 属性：HttpOnly、Secure、SameSite=Lax、Path=/。
	cookie := resp.Header.Get("Set-Cookie")
	for _, want := range []string{"HttpOnly", "Secure", "SameSite=Lax", "Path=/", "umodel_session="} {
		if !strings.Contains(cookie, want) {
			t.Fatalf("Set-Cookie 缺少 %s: %s", want, cookie)
		}
	}
	testkit.Expect(t, resp.str("csrf_token") != "", true)

	// GET /session 返回同一 csrf_token（由会话令牌推导）。
	me := h.request("GET", "/api/v1/session", s.token, "", "", nil)
	testkit.Expect(t, me.Code, 200)
	testkit.Expect(t, me.str("csrf_token"), s.csrf)
	testkit.Expect(t, me.Body["user"].(map[string]any)["login"], "admin")

	// 登出后会话失效。
	logout := h.request("DELETE", "/api/v1/session", s.token, s.csrf, "", nil)
	testkit.Expect(t, logout.Code, http.StatusNoContent)
	after := h.request("GET", "/api/v1/session", s.token, "", "", nil)
	testkit.Expect(t, after.Code, http.StatusUnauthorized)
	testkit.Expect(t, after.str("code"), "LOGIN_REQUIRED")
}

// TestLoginFailures 覆盖错误口令的统一错误与 401。
func TestLoginFailures(t *testing.T) {
	h := newHarness(t)
	wrong := h.request("POST", "/api/v1/session", "", "", "", loginInput{Login: "admin", Password: "nope"})
	testkit.Expect(t, wrong.Code, http.StatusUnauthorized)
	testkit.Expect(t, wrong.str("code"), "INVALID_CREDENTIALS")
	unknown := h.request("POST", "/api/v1/session", "", "", "", loginInput{Login: "ghost", Password: "nope"})
	// 账号不存在与口令错误响应一致（不区分）。
	testkit.Expect(t, unknown.Code, wrong.Code)
	testkit.Expect(t, unknown.str("code"), wrong.str("code"))
	testkit.Expect(t, unknown.str("message"), wrong.str("message"))
	// 失败审计不含口令。
	items, _, err := h.auditLog.Query(t.Context(), audit.Filter{Action: audit.ActionSessionLogin, Limit: 50})
	if err != nil {
		t.Fatalf("查审计: %v", err)
	}
	testkit.Expect(t, len(items), 2)
	raw, _ := json.Marshal(items)
	requireNoSecret(t, raw, "nope")
}

// TestUnauthenticatedAndCSRF 覆盖 401 与 CSRF 校验。
func TestUnauthenticatedAndCSRF(t *testing.T) {
	h := newHarness(t)
	noSession := h.request("GET", "/api/v1/targets", "", "", "", nil)
	testkit.Expect(t, noSession.Code, http.StatusUnauthorized)
	testkit.Expect(t, noSession.str("code"), "LOGIN_REQUIRED")

	s := h.loginAdmin()
	noCSRF := h.request("POST", "/api/v1/targets", s.token, "", "", TargetCreateInput{
		Endpoint: "http://umodel.test", Workspace: "w", Environment: "p", Domain: "d", Formal: false,
	})
	testkit.Expect(t, noCSRF.Code, http.StatusForbidden)
	testkit.Expect(t, noCSRF.str("code"), "CSRF_INVALID")
	badCSRF := h.request("POST", "/api/v1/targets", s.token, "wrong-csrf", "", TargetCreateInput{
		Endpoint: "http://umodel.test", Workspace: "w", Environment: "p", Domain: "d", Formal: false,
	})
	testkit.Expect(t, badCSRF.Code, http.StatusForbidden)
	testkit.Expect(t, badCSRF.str("code"), "CSRF_INVALID")
}

// TestChangePasswordRevokesSession 覆盖改密后旧会话失效。
func TestChangePasswordRevokesSession(t *testing.T) {
	h := newHarness(t)
	s := h.loginAdmin()
	change := h.request("POST", "/api/v1/me/password", s.token, s.csrf, "",
		passwordChangeInput{CurrentPassword: "admin-pw", NewPassword: "brand-new-pw"})
	testkit.Expect(t, change.Code, http.StatusNoContent)
	old := h.request("GET", "/api/v1/session", s.token, "", "", nil)
	testkit.Expect(t, old.Code, http.StatusUnauthorized)
	// 新口令可登录。
	relogin, resp := h.login("admin", "brand-new-pw")
	if relogin == nil {
		t.Fatalf("新口令登录失败: %v", resp.Body)
	}
}

// TestLoginRateLimit 覆盖 429 与指数退避提示。
func TestLoginRateLimit(t *testing.T) {
	h := newHarness(t)
	var limited *response
	for i := 0; i < 6; i++ {
		resp := h.request("POST", "/api/v1/session", "", "", "", loginInput{Login: "admin", Password: "bad-" + string(rune('a'+i))})
		if resp.Code == http.StatusTooManyRequests {
			limited = resp
		}
	}
	if limited == nil {
		t.Fatalf("连续失败后应出现 429")
	}
	testkit.Expect(t, limited.str("code"), "RATE_LIMITED")
	details := limited.Body["details"].(map[string]any)
	testkit.Expect(t, details["retry_after_seconds"].(float64) > 0, true)
	// 正确口令在限速窗口内同样被拒。
	blocked := h.request("POST", "/api/v1/session", "", "", "", loginInput{Login: "admin", Password: "admin-pw"})
	testkit.Expect(t, blocked.Code, http.StatusTooManyRequests)
}

// TestLoginRateLimitIgnoresForwardedFor 覆盖：引擎不信任任何代理（SetTrustedProxies(nil)），
// ClientIP 取 TCP 对端地址；攻击者轮换 X-Forwarded-For 无法绕过 (账号,IP) 限速计数。
func TestLoginRateLimitIgnoresForwardedFor(t *testing.T) {
	h := newHarness(t)

	// 直读 ClientIP：任意伪造头不改变取值，ClientIP 等于 TCP 对端地址。
	engine, ok := h.handler.(*gin.Engine)
	if !ok {
		t.Fatalf("handler 应为 *gin.Engine")
	}
	engine.GET("/__client_ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })
	probe := httptest.NewRequest(http.MethodGet, "/__client_ip", nil)
	probe.Header.Set("X-Forwarded-For", "203.0.113.9")
	probe.Header.Set("X-Real-IP", "203.0.113.8")
	probe.RemoteAddr = "192.0.2.10:5555"
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, probe)
	testkit.Expect(t, rec.Body.String(), "192.0.2.10")

	// 同一账号连续失败并轮换伪造 XFF，与不携带 XFF 的请求共享同一限速计数。
	login := func(xff string) *response {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/session",
			strings.NewReader(`{"login":"admin","password":"spoofed"}`))
		req.Header.Set("Content-Type", "application/json")
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		return h.rawRequest(req)
	}
	for _, xff := range []string{"9.9.9.9", "8.8.8.8", "7.7.7.7"} {
		resp := login(xff)
		testkit.Expect(t, resp.Code, http.StatusUnauthorized)
		testkit.Expect(t, resp.str("code"), "INVALID_CREDENTIALS")
	}
	// 达到阈值（3 次失败）后，无论是否携带 XFF、携带何值，一律 429。
	for _, xff := range []string{"", "1.2.3.4", "5.6.7.8"} {
		resp := login(xff)
		testkit.Expect(t, resp.Code, http.StatusTooManyRequests)
		testkit.Expect(t, resp.str("code"), "RATE_LIMITED")
	}
	// 正确口令在限速窗口内同样被拒（伪造 XFF 不换计数器）。
	correct := httptest.NewRequest(http.MethodPost, "/api/v1/session",
		strings.NewReader(`{"login":"admin","password":"admin-pw"}`))
	correct.Header.Set("Content-Type", "application/json")
	correct.Header.Set("X-Forwarded-For", "4.4.4.4")
	resp := h.rawRequest(correct)
	testkit.Expect(t, resp.Code, http.StatusTooManyRequests)
}

// TestSessionExpiry 模拟时间推进到 TTL 之后，旧会话 401、重新登录恢复。
func TestSessionExpiry(t *testing.T) {
	h := newHarness(t)
	s := h.loginAdmin()
	h.now = h.now.Add(auth.SessionTTL + time.Minute)
	expired := h.request("GET", "/api/v1/session", s.token, "", "", nil)
	testkit.Expect(t, expired.Code, http.StatusUnauthorized)
	// 过期会话行在下一次登录时清理；重新登录恢复访问。
	fresh := h.loginAdmin()
	ok := h.request("GET", "/api/v1/session", fresh.token, "", "", nil)
	testkit.Expect(t, ok.Code, http.StatusOK)
}
