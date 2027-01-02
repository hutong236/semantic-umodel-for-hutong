package api

import (
	"net/http"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// TestConnectionGetETag 覆盖 BUG-9：GET /sources/cmdb/connection 两个分支都必须
// 携带 ETag（=目标修订，与 selection/mapping GET 同口径），否则前端读不到现行
// 修订、保存必 412，凭据 PUT 连锁永不执行。
func TestConnectionGetETag(t *testing.T) {
	h := newHarness(t)
	admin := h.loginAdmin()
	target, _, _ := h.createTarget(admin, "ymall-test", "prod", false)
	connPath := "/api/v1/targets/" + target + "/sources/cmdb/connection"
	body := map[string]any{"url": "http://cmdb.test", "auth": "none", "timeout_seconds": 5, "retries": 0}

	// 未配置（新目标 404）：错误响应同样携带 ETag="目标修订"。
	missed := h.request("GET", connPath, admin.token, "", "", nil)
	testkit.Expect(t, missed.Code, http.StatusNotFound)
	testkit.Expect(t, missed.str("code"), "NOT_FOUND")
	testkit.Expect(t, missed.Header.Get("ETag"), etagOf(1))

	// 按未配置响应的 ETag 首存 → 200，修订推进到 2。
	first := h.request("PUT", connPath, admin.token, admin.csrf, missed.Header.Get("ETag"), body)
	testkit.Expect(t, first.Code, http.StatusOK)
	testkit.Expect(t, first.num("revision"), 2)

	// 已配置 GET → 200 + ETag="目标修订"。
	got := h.request("GET", connPath, admin.token, "", "", nil)
	testkit.Expect(t, got.Code, http.StatusOK)
	testkit.Expect(t, got.Header.Get("ETag"), etagOf(2))
	testkit.Expect(t, got.str("url"), "http://cmdb.test")

	// 跨组件写（settings 推进共享修订）后用旧 ETag 保存 → 412 REVISION_MISMATCH。
	settingSave := h.request("PUT", "/api/v1/targets/"+target+"/settings", admin.token, admin.csrf, got.Header.Get("ETag"),
		map[string]any{
			"domain": "aiops", "formal": false, "batch_size": 100,
			"history_retention_days": 90, "enabled_sources": []string{"cmdb"},
			"umodel_auth": "none", "umodel_timeout_seconds": 5, "umodel_retries": 0,
		})
	testkit.Expect(t, settingSave.Code, http.StatusOK)
	testkit.Expect(t, settingSave.num("revision"), 3)
	stale := h.request("PUT", connPath, admin.token, admin.csrf, got.Header.Get("ETag"), body)
	testkit.Expect(t, stale.Code, http.StatusPreconditionFailed)
	testkit.Expect(t, stale.str("code"), "REVISION_MISMATCH")

	// 重读 GET 拿到推进后的 ETag，再保存 → 200（412 重试闭环）。
	reread := h.request("GET", connPath, admin.token, "", "", nil)
	testkit.Expect(t, reread.Code, http.StatusOK)
	testkit.Expect(t, reread.Header.Get("ETag"), etagOf(3))
	retry := h.request("PUT", connPath, admin.token, admin.csrf, reread.Header.Get("ETag"), body)
	testkit.Expect(t, retry.Code, http.StatusOK)
	testkit.Expect(t, retry.num("revision"), 4)
	final := h.request("GET", connPath, admin.token, "", "", nil)
	testkit.Expect(t, final.Header.Get("ETag"), etagOf(4))
}
