package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/connectors/cmdb"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/connectors/cmdb/cmdbtest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/httpclient"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/jobs"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/umodel"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/umodel/umodeltest"
)

// m2 组装带任务运行器与两个模拟服务的完整 API 环境。
type m2 struct {
	*harness
	cmdb   *cmdbtest.Mock
	umodel *umodeltest.Mock
	target string
	etag   string
}

var m2Now = time.Unix(1798473797, 0)

func newM2(t *testing.T) *m2 {
	t.Helper()
	h := newHarness(t)
	cm := cmdbtest.New(t)
	um := umodeltest.New()
	t.Cleanup(um.Close)
	// 预置账号 admin/designer/operator/viewer。
	h.seedUser("u-designer", "designer", "designer", "designer-pw")
	h.seedUser("u-operator", "operator", "operator", "operator-pw")

	// 运行器（指向模拟服务）。
	reader := &model.Reader{HTTP: httpclient.New(5*time.Second, 0), Store: h.store, Now: func() time.Time { return m2Now }}
	runner := &jobs.Runner{
		Store: h.store, Secrets: h.secret(),
		Connectors: map[string]domain.Connector{"cmdb": cmdb.New(httpclient.New(5*time.Second, 0))},
		Reader:     reader,
		Writer:     &umodel.Writer{HTTP: httpclient.New(5*time.Second, 0), Now: func() time.Time { return m2Now }},
		Now:        func() time.Time { return m2Now },
	}
	// 重新装配路由（Runner 注入）。
	h.handler = NewRouter(Dependencies{
		Store: h.store, Secret: h.secret(), Sessions: h.sessions(),
		Limiter: h.limiter(), Audit: h.auditLog,
		Now:    func() time.Time { return h.now },
		Runner: runner,
	})
	// 受理后异步执行：测试结束前停掉执行器（cleanup 后进先出：先停执行器再关模拟服务）。
	t.Cleanup(runner.Shutdown)
	m := &m2{harness: h, cmdb: cm, umodel: um}
	m.setup()
	return m
}

// setup 登记并激活目标 ymall-test，保存 connection/凭据/selection，预读模型。
func (m *m2) setup() {
	m.t.Helper()
	// 直接落库建立目标（端点指向模拟 uModel；target_identity 触发器禁止事后改端点，
	// 且测试禁止任何真实网络请求）。
	m.target = "t-m2"
	if err := m.store.Tx(context.Background(), func(tx *sql.Tx) error {
		if err := m.store.CreateTargetTx(tx, storage.Target{
			ID: m.target, Endpoint: m.umodel.URL(), Workspace: "ymall-test",
			Environment: "prod", Domain: "aiops",
			Revision: 1, ExecutionRevision: 1, CreatedAt: m2Now.Unix(),
		}, []byte(`{"domain":"aiops","formal":false,"batch_size":100,"history_retention_days":90,"enabled_sources":["cmdb"],"umodel_auth":"none","umodel_timeout_seconds":5,"umodel_retries":0}`),
			[]byte(`{"enabled":false,"sync_interval_seconds":300,"sync_retry_count":0,"sync_retry_delay_seconds":60}`), "", m2Now.Unix()); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE targets SET active=1 WHERE id=?`, m.target)
		return err
	}); err != nil {
		m.t.Fatalf("建立目标: %v", err)
	}
	m.etag = etagOf(1)
	// settings：启用 cmdb。
	m.put("settings", map[string]any{
		"domain": "aiops", "formal": false, "batch_size": 100,
		"history_retention_days": 90, "enabled_sources": []string{"cmdb"},
		"umodel_auth": "none", "umodel_timeout_seconds": 5, "umodel_retries": 0,
	})
	// connection 指向模拟 CMDB；凭据密文落库。
	m.put("sources/cmdb/connection", map[string]any{
		"url": m.cmdb.URL(), "auth": "login", "timeout_seconds": 5, "retries": 0,
		"options": map[string]any{"login_path": "/api/v1/auth/login", "token_path": "data.token", "page_size": 40, "max_pages": 10},
	})
	admin := m.loginAdmin()
	cred := m.request("PUT", "/api/v1/targets/"+m.target+"/credentials/cmdb", admin.token, admin.csrf, m.etag,
		SecretInput{Username: "svc", Password: strPtr("pw")})
	if cred.Code != http.StatusOK {
		m.t.Fatalf("保存凭据失败: %d %v", cred.Code, cred.Body)
	}
	m.etag = cred.Header.Get("ETag")
	m.put("sources/cmdb/selection", map[string]any{"include_device_ids": []int{54, 59, 60, 55, 56, 57, 58}})
	// 预读模型建立副本（试算冻结与 GET P/model 的 cached=false 首次读取），
	// 再按兼容指纹落库默认 mapping 与 composition。
	reader := &model.Reader{HTTP: httpclient.New(5*time.Second, 0), Store: m.store, Now: func() time.Time { return m2Now }}
	if _, _, err := reader.Read(context.Background(), m.target, domain.Target{
		Endpoint: m.umodel.URL(), Workspace: "ymall-test", Environment: "prod", DomainName: "aiops",
	}); err != nil {
		m.t.Fatalf("预读模型: %v", err)
	}
	snap, err := m.store.LatestModelSnapshot(context.Background(), m.target)
	if err != nil {
		m.t.Fatalf("读取模型副本: %v", err)
	}
	if err := m.store.Tx(context.Background(), func(tx *sql.Tx) error {
		if err := m.store.AppendConfigTx(tx, m.target, 1, "mapping", "cmdb", snap.Compatibility, mustJSON(defaultMappingPayload()), "", m2Now.Unix()); err != nil {
			return err
		}
		return m.store.AppendConfigTx(tx, m.target, 1, "composition", "", snap.Compatibility, mustJSON(defaultCompositionBody()), "", m2Now.Unix())
	}); err != nil {
		m.t.Fatalf("落库默认配置: %v", err)
	}
}

// put 全量保存一个全局组件（settings）或来源组件（connection/selection）。
// 覆盖前一个 put：统一走本方法。

// request 带 Idempotency-Key 的请求。
func (m *m2) request(method, path, token, csrf, ifMatch string, body any, idem ...string) *response {
	m.t.Helper()
	req := m.newRequest(method, path, token, csrf, ifMatch, body)
	if len(idem) > 0 && idem[0] != "" {
		req.Header.Set("Idempotency-Key", idem[0])
	}
	return m.rawRequest(req)
}

// put 全量保存一个组件（settings 或来源组件）。
func mustJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

func defaultCompositionBody() map[string]any {
	return map[string]any{
		"providers": map[string]any{
			"application": []string{"cmdb"}, "resource": []string{"cmdb"},
			"service": []string{"cmdb", "log", "metric", "trace", "alert"},
		},
		"fields":           map[string]any{},
		"derivedRelations": []any{},
		"keepAlive":        map[string]any{"default": 86400, "application": 86400, "resource": 86400},
	}
}

func (m *m2) put(path string, body map[string]any) {
	m.t.Helper()
	admin := m.loginAdmin()
	full := "/api/v1/targets/" + m.target + "/" + path
	resp := m.request("PUT", full, admin.token, admin.csrf, m.etag, body)
	if resp.Code != http.StatusOK {
		m.t.Fatalf("保存 %s 失败: %d %v", path, resp.Code, resp.Body)
	}
	m.etag = resp.Header.Get("ETag")
}

// collect 通过 API 执行一次独立采集并等待终态（受理后异步执行）。
func (m *m2) collect() string {
	m.t.Helper()
	admin := m.loginAdmin()
	resp := m.request("POST", "/api/v1/targets/"+m.target+"/sources/cmdb/collections",
		admin.token, admin.csrf, m.etag, nil, "collect-key-1")
	if resp.Code != http.StatusAccepted {
		m.t.Fatalf("采集受理失败: %d %v", resp.Code, resp.Body)
	}
	m.etag = resp.Header.Get("ETag")
	runID := resp.str("run_id")
	m.waitRunTerminal(runID)
	return runID
}

// trial 通过 API 执行一次试算并等待终态（受理后异步执行）。
func (m *m2) trial() string {
	m.t.Helper()
	s := m.loginRole("designer", "designer-pw")
	resp := m.request("POST", "/api/v1/targets/"+m.target+"/trials",
		s.token, s.csrf, m.etag, map[string]any{"sources": []string{"cmdb"}}, "trial-key-1")
	if resp.Code != http.StatusAccepted {
		m.t.Fatalf("试算受理失败: %d %v", resp.Code, resp.Body)
	}
	runID := resp.str("run_id")
	m.waitRunTerminal(runID)
	return runID
}

// loginRole 按角色登录。
func (h *harness) loginRole(login, password string) *session {
	s, resp := h.login(login, password)
	if s == nil {
		h.t.Fatalf("%s 登录失败: %v", login, resp.Body)
	}
	return s
}

// TestM2SnapshotAndRecords：采集成功整体替换；records 按目录字段过滤；非目录字段 422。
func TestM2SnapshotAndRecords(t *testing.T) {
	m := newM2(t)
	m.collect()
	snapResp := m.request("GET", "/api/v1/targets/"+m.target+"/sources/cmdb/snapshot", m.loginAdmin().token, "", "", nil)
	if snapResp.Code != 200 {
		t.Fatalf("读取快照失败: %d", snapResp.Code)
	}
	if snapResp.Body["current"] != true {
		t.Fatalf("快照应为 current: %v", snapResp.Body)
	}

	// 记录过滤：目录字段 field_values.app_code=mall。
	filter, _ := json.Marshal(map[string]any{"field_values.app_code": "mall"})
	encoded := url.QueryEscape(string(filter))
	recResp := m.request("GET", "/api/v1/targets/"+m.target+"/sources/cmdb/snapshots/"+snapResp.str("id")+
		"/records?filter="+encoded, m.loginAdmin().token, "", "", nil)
	if recResp.Code != 200 {
		t.Fatalf("过滤读取失败: %d %v", recResp.Code, recResp.Body)
	}
	items := recResp.Body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("app_code=mall 应命中 1 台设备，实际 %d", len(items))
	}

	// 非目录字段 → 422 INVALID_SCOPE。
	badFilter, _ := json.Marshal(map[string]any{"not_in_catalog": 1})
	badResp := m.request("GET", "/api/v1/targets/"+m.target+"/sources/cmdb/snapshots/"+snapResp.str("id")+
		"/records?filter="+url.QueryEscape(string(badFilter)), m.loginAdmin().token, "", "", nil)
	testkit.Expect(t, badResp.Code, 422)
	testkit.Expect(t, badResp.str("code"), "INVALID_SCOPE")
}

// TestM2MappingConditions：缺条件 428；模型指纹过期 412（details.model）；
// 快照过期 412（details.snapshot）；模型完全不可读 503。
func TestM2MappingConditions(t *testing.T) {
	m := newM2(t)
	m.collect()
	admin := m.loginAdmin()

	// 当前模型指纹与快照 ID。
	modelResp := m.request("GET", "/api/v1/targets/"+m.target+"/model", admin.token, "", "", nil)
	if modelResp.Code != 200 {
		t.Fatalf("读取模型失败: %d", modelResp.Code)
	}
	fingerprint := modelResp.str("fingerprint")
	snapResp := m.request("GET", "/api/v1/targets/"+m.target+"/sources/cmdb/snapshot", admin.token, "", "", nil)
	snapshotID := snapResp.str("id")
	mappingBody := defaultMappingPayload()

	// 缺条件头 → 428。
	missing := m.request("PUT", "/api/v1/targets/"+m.target+"/sources/cmdb/mapping",
		admin.token, admin.csrf, m.etag, mappingBody)
	testkit.Expect(t, missing.Code, 428)
	testkit.Expect(t, missing.str("code"), "REVISION_REQUIRED")

	// 模型指纹过期 → 412，details 标明 model。
	staleModel := m.rawRequest(m.withHeaders("PUT", "/api/v1/targets/"+m.target+"/sources/cmdb/mapping",
		admin, m.etag, map[string]string{"If-Model-Match": "fp-stale", "If-Snapshot-Match": snapshotID}, mappingBody))
	testkit.Expect(t, staleModel.Code, 412)
	if details, _ := staleModel.Body["details"].(map[string]any); details["changed"] != "model" {
		t.Fatalf("412 应标明 model 变更: %v", staleModel.Body)
	}

	// 快照过期 → 412，details 标明 snapshot 并提示重新采集。
	staleSnap := m.rawRequest(m.withHeaders("PUT", "/api/v1/targets/"+m.target+"/sources/cmdb/mapping",
		admin, m.etag, map[string]string{"If-Model-Match": fingerprint, "If-Snapshot-Match": "snap-stale"}, mappingBody))
	testkit.Expect(t, staleSnap.Code, 412)
	if details, _ := staleSnap.Body["details"].(map[string]any); details["changed"] != "snapshot" {
		t.Fatalf("412 应标明 snapshot 变更: %v", staleSnap.Body)
	}

	// 正确保存（条件齐备，候选路径写法合法）→ 推进修订。
	saveResp := m.rawRequest(m.withHeaders("PUT", "/api/v1/targets/"+m.target+"/sources/cmdb/mapping",
		admin, m.etag, map[string]string{"If-Model-Match": fingerprint, "If-Snapshot-Match": snapshotID}, mappingBody))
	testkit.Expect(t, saveResp.Code, 200)

	// 模型完全不可读（无副本）→ 503：用全新目标验证。
	targetB, etagB, _ := m.createTarget(admin, "ymall", "prod", true)
	m.request("POST", "/api/v1/targets/"+targetB+"/activate", admin.token, admin.csrf, etagB, ActivateTargetInput{ConfirmWorkspace: "ymall"})
	fresh := m.rawRequest(m.withHeaders("PUT", "/api/v1/targets/"+targetB+"/sources/cmdb/mapping",
		admin, etagB, map[string]string{"If-Model-Match": "fp-x", "If-Snapshot-Match": "snap-x"}, mappingBody))
	testkit.Expect(t, fresh.Code, 503)
	testkit.Expect(t, fresh.str("code"), "MODEL_UNAVAILABLE")
}

// TestM2MappingRoundTrip：PUT 成功后 GET 必须回读与保存一致的配置体（返工 D1：
// GET mapping 曾按完整指纹回查 config_versions，而保存落的是兼容指纹，恒回 {}）；
// selection 的保存与回读口径一致，同样验证。
func TestM2MappingRoundTrip(t *testing.T) {
	m := newM2(t)
	m.collect()
	admin := m.loginAdmin()

	modelResp := m.request("GET", "/api/v1/targets/"+m.target+"/model", admin.token, "", "", nil)
	if modelResp.Code != 200 {
		t.Fatalf("读取模型失败: %d", modelResp.Code)
	}
	fingerprint := modelResp.str("fingerprint")
	snapResp := m.request("GET", "/api/v1/targets/"+m.target+"/sources/cmdb/snapshot", admin.token, "", "", nil)
	snapshotID := snapResp.str("id")
	mappingBody := defaultMappingPayload()

	save := m.rawRequest(m.withHeaders("PUT", "/api/v1/targets/"+m.target+"/sources/cmdb/mapping",
		admin, m.etag, map[string]string{"If-Model-Match": fingerprint, "If-Snapshot-Match": snapshotID}, mappingBody))
	testkit.Expect(t, save.Code, 200)
	m.etag = save.Header.Get("ETag")

	got := m.request("GET", "/api/v1/targets/"+m.target+"/sources/cmdb/mapping", admin.token, "", "", nil)
	testkit.Expect(t, got.Code, 200)
	if gotJSON, wantJSON := mustJSON(got.Body), mustJSON(mappingBody); string(gotJSON) != string(wantJSON) {
		t.Fatalf("GET mapping 应回读保存的配置体: got %s want %s", gotJSON, wantJSON)
	}

	// selection：保存与回读一致。
	selection := map[string]any{"include_device_ids": []int{54, 59}}
	put := m.request("PUT", "/api/v1/targets/"+m.target+"/sources/cmdb/selection", admin.token, admin.csrf, m.etag, selection)
	testkit.Expect(t, put.Code, 200)
	m.etag = put.Header.Get("ETag")
	gotSel := m.request("GET", "/api/v1/targets/"+m.target+"/sources/cmdb/selection", admin.token, "", "", nil)
	testkit.Expect(t, gotSel.Code, 200)
	if gotJSON, wantJSON := mustJSON(gotSel.Body), mustJSON(selection); string(gotJSON) != string(wantJSON) {
		t.Fatalf("GET selection 应回读保存的配置体: got %s want %s", gotJSON, wantJSON)
	}
}

// TestM2TrialAndSyncE2E：API 层采集 → 试算（零写）→ 确认同步（写入 ymall-test mock）。
func TestM2TrialAndSyncE2E(t *testing.T) {
	m := newM2(t)
	m.collect()
	trialID := m.trial()

	// 试算零远端写。
	writes := 0
	for _, r := range m.umodel.Requests() {
		if strings.HasSuffix(r.Path, ":write") || strings.HasSuffix(r.Path, "/elements") {
			writes++
		}
	}
	testkit.Expect(t, writes, 0)

	// 查询试算运行：eligible=true。
	op := m.loginRole("operator", "operator-pw")
	runResp := m.request("GET", "/api/v1/targets/"+m.target+"/runs/"+trialID, op.token, "", "", nil)
	if runResp.Code != 200 {
		t.Fatalf("读取试算失败: %d", runResp.Code)
	}
	if eligible, _ := runResp.Body["eligible"].(bool); !eligible {
		t.Fatalf("试算应可确认: %v", runResp.Body["summary"])
	}

	// 确认同步（entry=input）；受理后异步执行，轮询等待终态。
	syncResp := m.request("POST", "/api/v1/targets/"+m.target+"/sync-runs", op.token, op.csrf, m.etag,
		map[string]any{"entry": "input", "confirm_workspace": "ymall-test", "trial_id": trialID}, "sync-key-1")
	if syncResp.Code != http.StatusAccepted {
		t.Fatalf("确认同步失败: %d %v", syncResp.Code, syncResp.Body)
	}
	syncID := syncResp.str("run_id")
	final := m.waitRunTerminal(syncID)
	testkit.Expect(t, final.str("status"), "succeeded")
	testkit.Expect(t, final.str("write_state"), "complete")

	// 回读核对记录随 summary 返回（R/ 端点可查），全部批次确认成功后 matched。
	summary, _ := final.Body["summary"].(map[string]any)
	readback, _ := summary["readback"].(map[string]any)
	if readback == nil {
		t.Fatalf("成功同步的 summary 应含 readback 核对记录: %v", summary)
	}
	testkit.Expect(t, readback["status"], "matched")

	// 模拟 uModel 收到 7 条实体与 7 条关系。
	testkit.Expect(t, m.umodel.EntityCount(), 7)
	testkit.Expect(t, m.umodel.RelationCount(), 7)

	// R/batches、R/results、R/diff、R/lineage、R/neighbors 可查。
	batches := m.request("GET", "/api/v1/targets/"+m.target+"/runs/"+syncID+"/batches", op.token, "", "", nil)
	if items, _ := batches.Body["items"].([]any); len(items) != 2 {
		t.Fatalf("应有 2 个批次: %v", batches.Body)
	}
	results := m.request("GET", "/api/v1/targets/"+m.target+"/runs/"+syncID+"/results?part=entities", op.token, "", "", nil)
	if results.Code != 200 {
		t.Fatalf("results 查询失败: %d", results.Code)
	}
	if results.Body["planned"] != true {
		t.Fatal("results 必须标注为计划集（planned=true）")
	}
	diff := m.request("GET", "/api/v1/targets/"+m.target+"/runs/"+syncID+"/diff?against=baseline", op.token, "", "", nil)
	testkit.Expect(t, diff.Code, 200)
	lineage := m.request("GET", "/api/v1/targets/"+m.target+"/runs/"+syncID+"/lineage?object_id=&field=owner", op.token, "", "", nil)
	if lineage.Code != 200 {
		t.Fatalf("lineage 查询失败: %d", lineage.Code)
	}
	// neighbors：以应用实体为起点。
	ents := results.Body["items"].([]any)
	var appID string
	for _, raw := range ents {
		e := raw.(map[string]any)
		if e["__entity_type__"] == "aiops.application" {
			appID = e["__entity_id__"].(string)
		}
	}
	if appID != "" {
		neighbors := m.request("GET", "/api/v1/targets/"+m.target+"/runs/"+syncID+
			"/neighbors?object_id="+appID+"&direction=out", op.token, "", "", nil)
		testkit.Expect(t, neighbors.Code, 200)
		if items, _ := neighbors.Body["items"].([]any); len(items) != 1 {
			t.Fatalf("应用出边应为 1 条（runs_on 59），实际 %d", len(items))
		}
	}
}

// TestM2ModelOfflineCached：查询接口失败但有副本 → cached=true 与原 read_at。
func TestM2ModelOfflineCached(t *testing.T) {
	m := newM2(t)
	m.collect()
	admin := m.loginAdmin()
	first := m.request("GET", "/api/v1/targets/"+m.target+"/model", admin.token, "", "", nil)
	testkit.Expect(t, first.boolField("cached"), false)
	readAt := first.str("read_at")

	m.umodel.SetQueryFail(true)
	second := m.request("GET", "/api/v1/targets/"+m.target+"/model", admin.token, "", "", nil)
	testkit.Expect(t, second.Code, 200)
	testkit.Expect(t, second.boolField("cached"), true)
	testkit.Expect(t, second.str("read_at"), readAt)
}

func defaultMappingPayload() map[string]any {
	return map[string]any{
		"entities": []map[string]any{
			{"record": "22", "entityType": "application"},
			{"record": "*", "entityType": "resource"},
		},
		"keys": map[string]any{
			"application": map[string]any{"mode": "template", "template": "cmdb:{id}"},
			"resource":    map[string]any{"mode": "template", "template": "cmdb:{id}"},
		},
		"fields": map[string]any{
			"application": []map[string]any{
				{"name": "cmdb_id", "mode": "paths", "paths": []string{"id"}},
				{"name": "display_name", "mode": "paths", "paths": []string{"name"}},
				{"name": "status", "mode": "paths", "paths": []string{"status"}},
				{"name": "owner", "mode": "paths", "paths": []string{"field_values.owner"}},
				{"name": "department", "mode": "paths", "paths": []string{"field_values.department"}},
				{"name": "version", "mode": "paths", "paths": []string{"field_values.version"}},
				{"name": "app_code", "mode": "paths", "paths": []string{"field_values.app_code"}, "required": true},
			},
			"resource": []map[string]any{
				{"name": "cmdb_id", "mode": "paths", "paths": []string{"id"}},
				{"name": "display_name", "mode": "paths", "paths": []string{"name"}},
				{"name": "status", "mode": "paths", "paths": []string{"status"}},
				{"name": "owner", "mode": "paths", "paths": []string{"field_values.owner"}},
				{"name": "department", "mode": "paths", "paths": []string{"field_values.department"}},
				{"name": "version", "mode": "paths", "paths": []string{"field_values.version"}},
				{"name": "resource_type", "mode": "paths", "paths": []string{"model_category"}},
				{"name": "hostname", "mode": "paths", "paths": []string{"field_values.hostname"}},
				{"name": "ip_address", "mode": "paths", "paths": []string{"field_values.ip_address", "field_values.IP"}},
			},
		},
		"relations": []map[string]any{
			{"from": "runs_on", "type": "runs_on", "attrs": map[string]any{"evidence_url": map[string]any{"mode": "template", "template": "{url}/devices/{source_device_id}"}}},
			{"from": "belongs_to", "type": "belongs_to", "attrs": map[string]any{"evidence_url": map[string]any{"mode": "template", "template": "{url}/devices/{source_device_id}"}}},
		},
	}
}
