// m2_model_test.go：GET P/model 的 503 语义（BUG-6）——模型完全不可读且无
// 本地副本时返回 503 MODEL_UNAVAILABLE 错误信封；有副本时仍 200 cached=true。
package api

import (
	"context"
	"database/sql"
	"net/http"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// TestGetModelUnavailableReturns503：query 不可用且无本地副本 → 503 信封
// code=MODEL_UNAVAILABLE，message 带原因；有副本时不触发（cached=true 200）。
func TestGetModelUnavailableReturns503(t *testing.T) {
	m := newM2(t)
	admin := m.loginAdmin()

	// 基线：在线读取正常 200（setup 已建副本，读取刷新）。
	ok := m.request("GET", "/api/v1/targets/"+m.target+"/model", admin.token, "", "", nil)
	testkit.Expect(t, ok.Code, http.StatusOK)

	// 有副本时 query 故障：仍 200 cached=true（Reader 降级，不走 503）。
	m.umodel.SetQueryFail(true)
	cached := m.request("GET", "/api/v1/targets/"+m.target+"/model", admin.token, "", "", nil)
	testkit.Expect(t, cached.Code, http.StatusOK)
	testkit.Expect(t, cached.boolField("cached"), true)

	// 清除本地副本后 query 仍故障：完全不可读 → 503 MODEL_UNAVAILABLE。
	if err := m.store.Tx(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM model_snapshots WHERE target_id = ?`, m.target)
		return err
	}); err != nil {
		t.Fatalf("清除模型副本: %v", err)
	}
	resp := m.request("GET", "/api/v1/targets/"+m.target+"/model", admin.token, "", "", nil)
	testkit.Expect(t, resp.Code, http.StatusServiceUnavailable)
	testkit.Expect(t, resp.str("code"), "MODEL_UNAVAILABLE")
	if resp.str("message") == "" {
		t.Fatalf("503 信封应带原因文本: %v", resp.Body)
	}
	if resp.str("request_id") == "" {
		t.Fatalf("503 信封应带 request_id: %v", resp.Body)
	}
}
