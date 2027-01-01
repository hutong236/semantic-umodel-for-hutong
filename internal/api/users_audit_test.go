package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// TestLastAdminProtection 覆盖停用/降级最后一个管理员 409。
func TestLastAdminProtection(t *testing.T) {
	h := newHarness(t)
	admin := h.loginAdmin()
	disable := h.request("PATCH", "/api/v1/users/u-admin", admin.token, admin.csrf, "\"1\"",
		UserEditInput{Enabled: boolPtr(false)})
	testkit.Expect(t, disable.Code, http.StatusConflict)
	testkit.Expect(t, disable.str("code"), "LAST_ADMIN")
	demote := h.request("PATCH", "/api/v1/users/u-admin", admin.token, admin.csrf, "\"1\"",
		UserEditInput{Role: strPtr("viewer")})
	testkit.Expect(t, demote.Code, http.StatusConflict)
	testkit.Expect(t, demote.str("code"), "LAST_ADMIN")
	// 账号保持 admin 且启用。
	user, _, err := h.store.UserByID(context.Background(), "u-admin")
	if err != nil {
		t.Fatalf("读取账号: %v", err)
	}
	testkit.Expect(t, user.Role, "admin")
	testkit.Expect(t, user.Enabled, true)

	// 有第二个可用管理员后可降级。
	h.seedUser("u-admin2", "admin2", "admin", "admin2-pw")
	second, _ := h.login("admin2", "admin2-pw")
	if second == nil {
		t.Fatalf("第二管理员登录失败")
	}
	demoteOK := h.request("PATCH", "/api/v1/users/u-admin2", admin.token, admin.csrf, "\"1\"",
		UserEditInput{Role: strPtr("viewer")})
	testkit.Expect(t, demoteOK.Code, http.StatusOK)
	testkit.Expect(t, demoteOK.Body["role"], "viewer")
	// 降级后其会话被吊销。
	sessionCheck := h.request("GET", "/api/v1/session", second.token, "", "", nil)
	testkit.Expect(t, sessionCheck.Code, http.StatusUnauthorized)
}

// TestUserManagement 覆盖建号、重复登录名与 412。
func TestUserManagement(t *testing.T) {
	h := newHarness(t)
	admin := h.loginAdmin()
	create := h.request("POST", "/api/v1/users", admin.token, admin.csrf, "",
		UserCreateInput{Login: "designer1", Password: "pw-123456", Role: "designer"})
	testkit.Expect(t, create.Code, http.StatusCreated)
	testkit.Expect(t, create.Body["role"], "designer")

	duplicate := h.request("POST", "/api/v1/users", admin.token, admin.csrf, "",
		UserCreateInput{Login: "designer1", Password: "pw-123456", Role: "viewer"})
	testkit.Expect(t, duplicate.Code, http.StatusConflict)
	testkit.Expect(t, duplicate.str("code"), "LOGIN_CONFLICT")

	badRole := h.request("POST", "/api/v1/users", admin.token, admin.csrf, "",
		UserCreateInput{Login: "x", Password: "pw", Role: "root"})
	testkit.Expect(t, badRole.Code, 422)

	// 非管理员不能建号。
	viewer := h.loginViewer()
	forbidden := h.request("POST", "/api/v1/users", viewer.token, viewer.csrf, "",
		UserCreateInput{Login: "y", Password: "pw", Role: "viewer"})
	testkit.Expect(t, forbidden.Code, http.StatusForbidden)

	// 修改账号需要 If-Match，过期 412。
	missing := h.request("PATCH", "/api/v1/users/u-viewer", admin.token, admin.csrf, "",
		UserEditInput{Role: strPtr("operator")})
	testkit.Expect(t, missing.Code, http.StatusPreconditionRequired)
	stale := h.request("PATCH", "/api/v1/users/u-viewer", admin.token, admin.csrf, "\"99\"",
		UserEditInput{Role: strPtr("operator")})
	testkit.Expect(t, stale.Code, http.StatusPreconditionFailed)

	// 非管理员不能查账号列表。
	listForbidden := h.request("GET", "/api/v1/users", viewer.token, "", "", nil)
	testkit.Expect(t, listForbidden.Code, http.StatusForbidden)
}

// TestAuditAccessAndFilters 覆盖 GET /audit 的角色与过滤分页。
func TestAuditAccessAndFilters(t *testing.T) {
	h := newHarness(t)
	admin := h.loginAdmin()
	viewer := h.loginViewer()

	// 非 admin 查询 403，且写 auth.forbidden 审计。
	denied := h.request("GET", "/api/v1/audit", viewer.token, "", "", nil)
	testkit.Expect(t, denied.Code, http.StatusForbidden)

	// 产生几类事件：登录失败、目标创建。
	h.request("POST", "/api/v1/session", "", "", "", loginInput{Login: "admin", Password: "wrong"})
	target, _, _ := h.createTarget(admin, "ymall-test", "prod", false)

	ctx := context.Background()
	items, _, err := h.auditLog.Query(ctx, audit.Filter{Limit: 100})
	if err != nil {
		t.Fatalf("查审计: %v", err)
	}
	testkit.Expect(t, len(items) >= 2, true)

	// action 过滤。
	onlyTargets, _, err := h.auditLog.Query(ctx, audit.Filter{Action: "target.create", Limit: 50})
	if err != nil {
		t.Fatalf("按 action 过滤: %v", err)
	}
	testkit.Expect(t, len(onlyTargets), 1)
	testkit.Expect(t, onlyTargets[0].TargetID, target)

	// actor 过滤。
	byAdmin, _, err := h.auditLog.Query(ctx, audit.Filter{ActorID: "u-admin", Limit: 50})
	if err != nil {
		t.Fatalf("按 actor 过滤: %v", err)
	}
	testkit.Expect(t, len(byAdmin) >= 1, true)

	// 403 授权失败被审计（viewer 查询被拒）。
	deniedEntries, _, err := h.auditLog.Query(ctx, audit.Filter{Action: audit.ActionForbidden, Limit: 50})
	if err != nil {
		t.Fatalf("查 403 审计: %v", err)
	}
	testkit.Expect(t, len(deniedEntries), 1)
	testkit.Expect(t, deniedEntries[0].Outcome, audit.OutcomeDenied)
	testkit.Expect(t, deniedEntries[0].ActorID, "u-viewer")

	// 分页：limit=1 翻页无重复、时间倒序。
	seen := map[string]bool{}
	cursor := ""
	count := 0
	previousAt := int64(1 << 62)
	for {
		pageItems, next, err := h.auditLog.Query(ctx, audit.Filter{Limit: 1, Cursor: cursor})
		if err != nil {
			t.Fatalf("分页: %v", err)
		}
		if len(pageItems) == 0 {
			break
		}
		for _, item := range pageItems {
			if seen[item.ID] {
				t.Fatalf("分页出现重复记录 %s", item.ID)
			}
			seen[item.ID] = true
			if item.CreatedAt > previousAt {
				t.Fatalf("分页顺序不是时间倒序")
			}
			previousAt = item.CreatedAt
			count++
		}
		if next == "" {
			break
		}
		cursor = next
	}
	testkit.Expect(t, count, len(items))

	// from/to 过滤（from 闭 to 开）。
	base := h.now.Unix()
	from := base - 1
	to := base + 1
	windowed, _, err := h.auditLog.Query(ctx, audit.Filter{From: &from, To: &to, Limit: 50})
	if err != nil {
		t.Fatalf("按时间过滤: %v", err)
	}
	testkit.Expect(t, len(windowed), len(items)) // 全部事件都在同一秒

	// HTTP 端点：管理员查询 + limit/cursor 分页 + action 过滤。
	first := h.request("GET", "/api/v1/audit?limit=2&action=target.create", admin.token, "", "", nil)
	testkit.Expect(t, first.Code, http.StatusOK)
	firstItems := first.Body["items"].([]any)
	testkit.Expect(t, len(firstItems), 1)
	testkit.Expect(t, first.str("next_cursor"), "")

	all := h.request("GET", "/api/v1/audit?limit=2", admin.token, "", "", nil)
	testkit.Expect(t, len(all.Body["items"].([]any)), 2)
	next := all.str("next_cursor")
	testkit.Expect(t, next != "", true)
	second := h.request("GET", "/api/v1/audit?limit=2&cursor="+next, admin.token, "", "", nil)
	testkit.Expect(t, len(second.Body["items"].([]any)), 2)

	// 时间过滤参数（RFC 3339）。
	windowedHTTP := h.request("GET", "/api/v1/audit?from=2000-01-01T00:00:00Z&to=2100-01-01T00:00:00Z", admin.token, "", "", nil)
	testkit.Expect(t, windowedHTTP.Code, http.StatusOK)
	testkit.Expect(t, len(windowedHTTP.Body["items"].([]any)) >= 4, true)
}

// boolPtr 测试辅助。
func boolPtr(b bool) *bool { return &b }

// TestForbiddenAuditTrail 确保 403 审计经 HTTP 层产生且无敏感信息。
func TestForbiddenAuditTrail(t *testing.T) {
	h := newHarness(t)
	viewer := h.loginViewer()
	h.request("POST", "/api/v1/targets", viewer.token, viewer.csrf, "", TargetCreateInput{
		Endpoint: "http://umodel.test", Workspace: "w", Environment: "p", Domain: "d", Formal: false,
	})
	items, _, err := h.auditLog.Query(context.Background(), audit.Filter{Action: audit.ActionForbidden, Limit: 10})
	if err != nil {
		t.Fatalf("查审计: %v", err)
	}
	testkit.Expect(t, len(items), 1)
	raw, _ := json.Marshal(items[0])
	requireNoSecret(t, raw, viewer.token, viewer.csrf)
}
