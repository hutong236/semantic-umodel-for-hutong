// m2_rework2_test.go：返工第 2 轮登记的缺口——受理成功审计（三条路径 outcome=accepted）、
// 202 受理契约（Accepted schema：status=queued，仅三个字段）、confirm_workspace 强制、
// 并发同键单驱动、异步执行的轮询等待。
package api

import (
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// eventually 有界轮询：cond 返回 true 时结束；超时后最后一次条件仍为 false 则返回 false。
func eventually(t *testing.T, limit time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(limit)
	for {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitRunTerminal 轮询 GET runs/{id} 直到终态（受理后异步执行），返回终态响应。
func (m *m2) waitRunTerminal(runID string) *response {
	m.t.Helper()
	var final *response
	ok := eventually(m.t, 10*time.Second, func() bool {
		resp := m.request("GET", "/api/v1/targets/"+m.target+"/runs/"+runID, m.loginAdmin().token, "", "", nil)
		if resp.Code != 200 {
			m.t.Fatalf("读取运行 %s 失败: %d %v", runID, resp.Code, resp.Body)
		}
		final = resp
		status := resp.str("status")
		return status != "queued" && status != "running"
	})
	if !ok {
		m.t.Fatalf("运行 %s 未在期限内进入终态: %v", runID, final.Body["status"])
	}
	return final
}

// submitCollection 提交一次采集（不等待终态），返回响应。
func (m *m2) submitCollection(key string) *response {
	m.t.Helper()
	admin := m.loginAdmin()
	return m.request("POST", "/api/v1/targets/"+m.target+"/sources/cmdb/collections",
		admin.token, admin.csrf, m.etag, nil, key)
}

// TestM2AcceptedReturnsQueued：202 仅表示受理——响应体按 Accepted schema 只有
// run_id/target_id/status 且 status=queued；运行随后异步进入终态。
func TestM2AcceptedReturnsQueued(t *testing.T) {
	m := newM2(t)
	admin := m.loginAdmin()
	resp := m.submitCollection("accepted-schema-key-1")
	testkit.Expect(t, resp.Code, http.StatusAccepted)

	// Accepted schema：additionalProperties=false，status 枚举 queued|running。
	keys := make([]string, 0, len(resp.Body))
	for k := range resp.Body {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	testkit.Expect(t, strings.Join(keys, ","), "run_id,status,target_id")
	testkit.Expect(t, resp.str("status"), "queued")

	runID := resp.str("run_id")
	// 提交后立刻查询：任务可能仍在 queued/running，最终进入终态。
	if !eventually(t, 10*time.Second, func() bool {
		run := m.request("GET", "/api/v1/targets/"+m.target+"/runs/"+runID, admin.token, "", "", nil)
		if run.Code != 200 {
			return false
		}
		status := run.str("status")
		return status != "queued" && status != "running"
	}) {
		t.Fatalf("运行 %s 未在期限内进入终态", runID)
	}
}

// TestM2AdmissionAudits：trial/sync/collection 三条受理路径在 T1 内各记一条
// outcome=accepted 的审计（actor、action、resource），失败路径仍记 failure。
func TestM2AdmissionAudits(t *testing.T) {
	m := newM2(t)
	m.collect()
	m.trial()

	op := m.loginRole("operator", "operator-pw")
	syncResp := m.request("POST", "/api/v1/targets/"+m.target+"/sync-runs", op.token, op.csrf, m.etag,
		map[string]any{"entry": "manual", "confirm_workspace": "ymall-test"}, "sync-audit-key-1")
	testkit.Expect(t, syncResp.Code, http.StatusAccepted)
	m.waitRunTerminal(syncResp.str("run_id"))

	for _, action := range []string{"run.collect", "run.trial", "run.sync"} {
		items, _, err := m.auditLog.Query(t.Context(), audit.Filter{Action: action, Limit: 50})
		if err != nil {
			t.Fatalf("查审计 %s: %v", action, err)
		}
		if len(items) == 0 {
			t.Fatalf("受理路径 %s 应有审计记录", action)
		}
		for _, item := range items {
			testkit.Expect(t, item.Outcome, "accepted")
			testkit.Expect(t, item.TargetID, m.target)
			testkit.Expect(t, item.ActorID != "", true)
			if item.Resource != "runs" {
				t.Fatalf("受理审计 resource 应为 runs: %v", item.Resource)
			}
		}
	}

	// 失败路径保留 failure 审计：缺 confirm_workspace 被拒。
	denied := m.request("POST", "/api/v1/targets/"+m.target+"/sync-runs", op.token, op.csrf, m.etag,
		map[string]any{"entry": "manual"}, "sync-audit-key-2")
	testkit.Expect(t, denied.Code, http.StatusUnprocessableEntity)
	failures, _, err := m.auditLog.Query(t.Context(), audit.Filter{Action: "run.sync", Limit: 50})
	if err != nil {
		t.Fatalf("查失败审计: %v", err)
	}
	foundFailure := false
	for _, item := range failures {
		if item.Outcome == "failure" {
			foundFailure = true
		}
	}
	if !foundFailure {
		t.Fatalf("被拒受理应记 failure 审计: %v", failures)
	}
}

// TestM2SyncRequiresConfirmWorkspace：缺 confirm_workspace 的 sync 提交被拒
// （422）且无 runs 行；正确 confirm_workspace 正常受理。
func TestM2SyncRequiresConfirmWorkspace(t *testing.T) {
	m := newM2(t)
	m.collect()
	op := m.loginRole("operator", "operator-pw")

	before := rowCount(t, m.harness, "SELECT COUNT(*) FROM runs WHERE target_id = ?", m.target)
	denied := m.request("POST", "/api/v1/targets/"+m.target+"/sync-runs", op.token, op.csrf, m.etag,
		map[string]any{"entry": "manual"}, "sync-confirm-missing-1")
	testkit.Expect(t, denied.Code, http.StatusUnprocessableEntity)
	testkit.Expect(t, denied.str("code"), "INVALID_SCOPE")
	testkit.Expect(t, rowCount(t, m.harness, "SELECT COUNT(*) FROM runs WHERE target_id = ?", m.target), before)

	// trial→sync 确认路径同样强制（entry=input）。
	trialID := m.trial()
	deniedInput := m.request("POST", "/api/v1/targets/"+m.target+"/sync-runs", op.token, op.csrf, m.etag,
		map[string]any{"entry": "input", "trial_id": trialID}, "sync-confirm-missing-2")
	testkit.Expect(t, deniedInput.Code, http.StatusUnprocessableEntity)
	testkit.Expect(t, rowCount(t, m.harness, "SELECT COUNT(*) FROM runs WHERE target_id = ?", m.target), before+1)

	// 错误的工作空间同样拒绝。
	wrong := m.request("POST", "/api/v1/targets/"+m.target+"/sync-runs", op.token, op.csrf, m.etag,
		map[string]any{"entry": "manual", "confirm_workspace": "ymall-wrong"}, "sync-confirm-wrong-1")
	testkit.Expect(t, wrong.Code, http.StatusUnprocessableEntity)
	testkit.Expect(t, rowCount(t, m.harness, "SELECT COUNT(*) FROM runs WHERE target_id = ?", m.target), before+1)

	// 正确确认正常受理并完成写入。
	ok := m.request("POST", "/api/v1/targets/"+m.target+"/sync-runs", op.token, op.csrf, m.etag,
		map[string]any{"entry": "manual", "confirm_workspace": "ymall-test"}, "sync-confirm-ok-1")
	testkit.Expect(t, ok.Code, http.StatusAccepted)
	final := m.waitRunTerminal(ok.str("run_id"))
	testkit.Expect(t, final.str("status"), "succeeded")
	testkit.Expect(t, final.str("write_state"), "complete")
}

// TestM2SyncCollectFailureStopsRound：sync 级采集 503（REQ-4 补显式断言）——
// 正式运行在采集阶段整轮停止：status=failed、write_state=none、零转换与零写入。
func TestM2SyncCollectFailureStopsRound(t *testing.T) {
	m := newM2(t)
	m.collect() // 先成功一次，保证准入（最近采集成功）与旧快照在场。

	m.cmdb.SetPage500(true)
	op := m.loginRole("operator", "operator-pw")
	syncResp := m.request("POST", "/api/v1/targets/"+m.target+"/sync-runs", op.token, op.csrf, m.etag,
		map[string]any{"entry": "manual", "confirm_workspace": "ymall-test"}, "sync-collect-503-1")
	testkit.Expect(t, syncResp.Code, http.StatusAccepted)

	final := m.waitRunTerminal(syncResp.str("run_id"))
	testkit.Expect(t, final.str("status"), "failed")
	testkit.Expect(t, final.str("write_state"), "none")
	testkit.Expect(t, final.str("error_code"), "SOURCE_FAILED")

	// 整轮停止：没有模型复核、实体/关系写请求（只有首轮成功采集留下的写请求为零）。
	for _, r := range m.umodel.Requests() {
		if strings.HasSuffix(r.Path, ":write") || strings.HasSuffix(r.Path, "/elements") {
			t.Fatalf("采集失败后不应有任何远端写入: %s", r.Path)
		}
	}
	// 旧快照保留（T2 失败回滚）：current 快照仍是首轮采集的 generation 1。
	snap, err := m.store.CurrentSnapshot(t.Context(), m.target, "cmdb")
	if err != nil {
		t.Fatalf("读取快照: %v", err)
	}
	testkit.Expect(t, snap.Generation, int64(1))
}

// TestM2ConcurrentSameKeySingleDrive：并发同键双提交——双方响应均为受理且
// 指向同一运行，恰一个 runs 行、恰一次采集驱动（Major-4）。
func TestM2ConcurrentSameKeySingleDrive(t *testing.T) {
	m := newM2(t)
	devicePageOnes := func() int {
		n := 0
		for _, r := range m.cmdb.Requests() {
			if r.Path == "/api/v1/devices" && strings.Contains(r.Query, "page=1") {
				n++
			}
		}
		return n
	}

	var wg sync.WaitGroup
	codes := make([]int, 2)
	ids := make([]string, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp := m.submitCollection("concurrent-same-key")
			codes[i], ids[i] = resp.Code, resp.str("run_id")
		}(i)
	}
	wg.Wait()
	testkit.Expect(t, codes[0], http.StatusAccepted)
	testkit.Expect(t, codes[1], http.StatusAccepted)
	testkit.Expect(t, ids[0], ids[1])

	testkit.Expect(t, rowCount(t, m.harness, "SELECT COUNT(*) FROM runs WHERE target_id = ?", m.target), 1)
	m.waitRunTerminal(ids[0])
	if drives := devicePageOnes(); drives != 1 {
		t.Fatalf("并发同键双提交应恰驱动一次采集，实际 %d 次", drives)
	}
}
