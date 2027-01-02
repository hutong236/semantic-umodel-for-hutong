package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/httpclient"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage/storagetest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// fixtureBytes 以本包 testdata 的 aiops 查询响应夹具构造输入（不引入 modeltest，
// 避免测试内 import 环）。
func fixtureBytes(t *testing.T) []byte {
	t.Helper()
	return fixtureFile(t, "aiops-query.json")
}

// realFixtureBytes 是真实查询响应形状夹具（BUG-6 ymall-test 实测形状：
// data.data 行式数组 + header 五列，5 entity_set + 9 entity_set_link + 8 其他 kind 行）。
func realFixtureBytes(t *testing.T) []byte {
	t.Helper()
	return fixtureFile(t, "aiops-query-real.json")
}

func fixtureFile(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("读取 aiops 模型夹具 %s: %v", name, err)
	}
	return raw
}

func TestParseAiopsQueryResponse(t *testing.T) {
	m, err := ParseQueryResponse("ymall-test", "aiops", fixtureBytes(t), 1798473797)
	if err != nil {
		t.Fatalf("解析 aiops 模型夹具: %v", err)
	}
	// aiops：entity_set 5、entity_set_link 9（umodel-model.md 第 1、2、3 节）。
	testkit.Expect(t, len(m.EntitySets), 5)
	testkit.Expect(t, len(m.Relations), 9)
	app, ok := m.EntitySetByName("aiops.application")
	if !ok {
		t.Fatal("缺少 aiops.application")
	}
	testkit.Expect(t, app.Kind, "application")
	// application：公共 5 + 特有 6 = 11 个字段；app_code 在 E2 后已在线上生效。
	testkit.Expect(t, len(app.Fields), 11)
	if !FieldsInclude(app, "app_code") {
		t.Fatal("aiops.application 应声明 app_code")
	}
	if IsProgramField("observed_sources") != true {
		t.Fatal("observed_sources 应为程序生成字段")
	}
	res := m.RelationsOf("runs_on")
	testkit.Expect(t, len(res), 3)
	for _, r := range res {
		if r.Src == "" || r.Dst == "" {
			t.Fatalf("关系元素缺少端点: %+v", r)
		}
	}
}

// TestParseAiopsRealQueryResponse：真实查询响应形状（BUG-6 ymall-test 实测）——
// data.data 行式数组按 header 列名定位，entity_set_link 语义与映射关系规则、
// C-01 派生规则（application contains service）同口径；其他 kind 不入模型元素。
func TestParseAiopsRealQueryResponse(t *testing.T) {
	raw := realFixtureBytes(t)
	m, err := ParseQueryResponse("ymall-test", "aiops", raw, 1798473797)
	if err != nil {
		t.Fatalf("解析真实形状夹具: %v", err)
	}
	// 5 entity_set + 9 entity_set_link；其余 8 行其他 kind 不入元素。
	testkit.Expect(t, len(m.EntitySets), 5)
	testkit.Expect(t, len(m.Relations), 9)

	// 实体集：Name 取行内全名，Kind 维持 shortName 语义；显示名取 spec.label
	// （真实形状为字符串，display_name 为 null，顶层无 label 列）。
	app, ok := m.EntitySetByName("aiops.application")
	if !ok {
		t.Fatal("缺少 aiops.application")
	}
	testkit.Expect(t, app.Kind, "application")
	testkit.Expect(t, app.Label, "应用")
	alert, ok := m.EntitySetByName("aiops.alert")
	if !ok {
		t.Fatal("缺少 aiops.alert")
	}
	testkit.Expect(t, alert.Label, "告警")
	// alert：公共 5 + 特有 9 = 14 个字段（真实样本 spec.fields 共 14 个）。
	testkit.Expect(t, len(alert.Fields), 14)
	// 字段显示名取 display_name.zh_cn（中文优先，英文兜底）。
	for _, f := range app.Fields {
		if f.Name != "environment" {
			continue
		}
		testkit.Expect(t, f.Type, "string")
		testkit.Expect(t, f.Label, "环境")
	}
	if !FieldsInclude(app, "app_code") {
		t.Fatal("aiops.application 应声明 app_code")
	}

	// 关系：Type 取 entity_link_type 短类型，Src/Dst 取端点全名——与默认关系
	// 映射规则（config defaults From/Type "contains"）、validate.RelationsOf 按
	// 短类型校验、convert.isLegalPair 按全名比较端点同口径；C-01 派生规则
	// （application contains service）据此可匹配。
	contains := m.RelationsOf("contains")
	testkit.Expect(t, len(contains), 1)
	testkit.Expect(t, contains[0].Name, "aiops.application_contains_service")
	testkit.Expect(t, contains[0].Src, "aiops.application")
	testkit.Expect(t, contains[0].Dst, "aiops.service")
	affects := m.RelationsOf("affects")
	testkit.Expect(t, len(affects), 1)
	testkit.Expect(t, affects[0].Src, "aiops.alert")
	testkit.Expect(t, affects[0].Dst, "aiops.service")

	// 其他 kind（event_set/log_set/metric_set/trace_set/storage_link/data_link/
	// external_storage/victoriametrics）不进实体集与关系元素。
	for _, name := range []string{
		"aiops.event.alert", "aiops.log.service", "aiops.metric.service",
		"aiops.trace.service", "aiops.victoriametrics.prod",
		"aiops.storage_link.log_service_vm", "aiops.data_link.log_service_vm",
		"aiops.external_storage.victoriametrics",
	} {
		if _, ok := m.EntitySetByName(name); ok {
			t.Fatalf("其他 kind %s 不应入实体集", name)
		}
		for _, r := range m.Relations {
			if r.Name == name {
				t.Fatalf("其他 kind %s 不应入关系元素", name)
			}
		}
	}

	// 完整响应 envelope 保留在 Document（含信封与全部 22 行原始数据）。
	testkit.Expect(t, m.Document["code"], "200")
	data, _ := m.Document["data"].(map[string]any)
	rows, _ := data["data"].([]any)
	testkit.Expect(t, len(rows), 22)
}

// TestQueryURLEscapesWorkspace：工作空间按 URL 路径段编码，含空格也能正确请求。
func TestQueryURLEscapesWorkspace(t *testing.T) {
	testkit.Expect(t, queryURL(domain.Target{Endpoint: "http://umodel.test", Workspace: "ymall AIOPS"}),
		"http://umodel.test/api/v1/query/ymall%20AIOPS/execute")
}

// Reader 在线读取含空格的工作空间：请求路径按编码后的形式到达查询端点。
func TestReaderWorkspacePathEscaped(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		_, _ = w.Write(fixtureBytes(t))
	}))
	defer srv.Close()
	r := newModelStore(t)
	tg := target(srv.URL)
	tg.Workspace = "ymall AIOPS"
	if _, cached, err := r.Read(context.Background(), "t1", tg); err != nil || cached {
		t.Fatalf("含空格工作空间读取失败: cached=%v err=%v", cached, err)
	}
	testkit.Expect(t, gotPath, "/api/v1/query/ymall%20AIOPS/execute")
}

// 兼容指纹剔除动态指标列表与版本漂移：metrics 变化不改变兼容指纹，但改变完整指纹。
func TestFingerprints(t *testing.T) {
	m, err := ParseQueryResponse("ymall-test", "aiops", fixtureBytes(t), 1798473797)
	if err != nil {
		t.Fatalf("解析 aiops 模型夹具: %v", err)
	}
	raw := fixtureBytes(t)
	drifted := strings.Replace(string(raw),
		`"name": "app:pod_status:ready"`, `"name": "app:pod_status:drifted"`, 1)
	if drifted == string(raw) {
		t.Fatal("夹具调整使指纹用例失效")
	}
	m2, err := ParseQueryResponse("ymall-test", "aiops", []byte(drifted), 1)
	if err != nil {
		t.Fatalf("解析漂移响应: %v", err)
	}
	if m.Fingerprint == m2.Fingerprint {
		t.Fatal("完整指纹应随指标清单变化")
	}
	if m.Compatibility != m2.Compatibility {
		t.Fatal("兼容指纹应忽略动态指标清单变化")
	}
	// 结构变化必须改变兼容指纹：更换 contains 关系的起点端点（JSON 层面改写）。
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("解析夹具: %v", err)
	}
	items := envelope["data"].([]any)
	changed := false
	for _, item := range items {
		el, ok := item.(map[string]any)
		if !ok || el["name"] != "aiops.application_contains_service" {
			continue
		}
		el["src"] = "aiops.resource"
		changed = true
	}
	if !changed {
		t.Fatal("夹缺少 contains 关系元素")
	}
	brokenRaw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("序列化改写响应: %v", err)
	}
	m3, err := ParseQueryResponse("ymall-test", "aiops", brokenRaw, 1)
	if err != nil {
		t.Fatalf("解析结构变化响应: %v", err)
	}
	if m.Compatibility == m3.Compatibility {
		t.Fatal("兼容指纹应随关系端点变化")
	}
}

// TestRealFixtureFingerprintDrift：真实形状（spec 列）的动态指标漂移——
// metric_set 行的 spec.metrics 变化不改变兼容指纹，但改变完整指纹。
// compatibilityFingerprint 的 spec.metrics 剔除分支仅真实形状触发，此处覆盖。
func TestRealFixtureFingerprintDrift(t *testing.T) {
	m, err := ParseQueryResponse("ymall-test", "aiops", realFixtureBytes(t), 1798473797)
	if err != nil {
		t.Fatalf("解析真实形状夹具: %v", err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(realFixtureBytes(t), &envelope); err != nil {
		t.Fatalf("解析真实夹具: %v", err)
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		t.Fatal("真实夹具缺少 data 对象")
	}
	header, _ := data["header"].([]any)
	col := map[string]int{}
	for i, h := range header {
		if name, ok := h.(string); ok {
			col[name] = i
		}
	}
	kindCol, specCol := col["kind"], col["spec"]
	rows, _ := data["data"].([]any)
	drifted := false
	for _, raw := range rows {
		row, ok := raw.([]any)
		if !ok || kindCol >= len(row) || row[kindCol] != "metric_set" {
			continue
		}
		spec, ok := row[specCol].(map[string]any)
		if !ok {
			continue
		}
		metrics, ok := spec["metrics"].([]any)
		if !ok || len(metrics) == 0 {
			continue
		}
		first, ok := metrics[0].(map[string]any)
		if !ok {
			continue
		}
		orig, _ := first["name"].(string)
		if orig == "" || orig == "app:pod_status:drifted" {
			t.Fatal("夹具调整使指纹用例失效")
		}
		first["name"] = "app:pod_status:drifted"
		drifted = true
	}
	if !drifted {
		t.Fatal("真实夹具缺少 metric_set 行或动态指标")
	}
	driftedRaw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("序列化漂移响应: %v", err)
	}
	m2, err := ParseQueryResponse("ymall-test", "aiops", driftedRaw, 1)
	if err != nil {
		t.Fatalf("解析漂移响应: %v", err)
	}
	if m.Compatibility != m2.Compatibility {
		t.Fatal("兼容指纹应忽略 spec.metrics 动态指标变化")
	}
	if m.Fingerprint == m2.Fingerprint {
		t.Fatal("完整指纹应随 spec.metrics 变化")
	}
}

// TestElementLabelFallback：实体集显示名回退链 el["label"] → spec["label"] →
// spec["display_name"]，字符串与双语对象统一归一，全部缺失时为空串。
func TestElementLabelFallback(t *testing.T) {
	cases := []struct {
		name string
		el   map[string]any
		spec map[string]any
		want string
	}{
		{"旧形状顶层label", map[string]any{"label": "应用"}, map[string]any{"label": "应用"}, "应用"},
		{"真实形状spec.label字符串", map[string]any{}, map[string]any{"label": "告警", "display_name": nil}, "告警"},
		{"spec.label双语对象中文优先", map[string]any{}, map[string]any{"label": map[string]any{"zh_cn": "实体", "en_us": "Entity"}}, "实体"},
		{"spec.label双语对象英文兜底", map[string]any{}, map[string]any{"label": map[string]any{"en_us": "Entity"}}, "Entity"},
		{"spec.label缺失退display_name", map[string]any{}, map[string]any{"display_name": "应用"}, "应用"},
		{"全部缺失为空串", map[string]any{}, map[string]any{}, ""},
	}
	for _, tc := range cases {
		if got := elementLabel(tc.el, tc.spec); got != tc.want {
			t.Errorf("%s: elementLabel = %q, 期望 %q", tc.name, got, tc.want)
		}
	}
}

// TestHeaderNamesPositional：header 列名按位置对齐——非字符串项视为无名列
// （保留位置、置空名），不压缩索引，后续列不整体错位；全部无名视为无 header。
func TestHeaderNamesPositional(t *testing.T) {
	testkit.Expect(t, headerNames([]any{"kind", nil, "name", 5}), []string{"kind", "", "name", ""})
	if got := headerNames([]any{nil, 5}); got != nil {
		t.Fatalf("全部无名应视为无 header: %v", got)
	}
	if headerNames("not-array") != nil {
		t.Fatal("非数组 header 应视为无 header")
	}
}

func newModelStore(t *testing.T) *Reader {
	t.Helper()
	store := storagetest.MustOpen(t, "model.db")
	// model_snapshots 以目标为外键：建立目标行。
	if err := store.Tx(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO targets
			(id, endpoint, workspace, environment, domain, formal, active, locked_at, revision, execution_revision, created_at)
			VALUES ('t1', 'http://umodel.test', 'ymall-test', 'prod', 'aiops', 0, 0, NULL, 1, 1, 1798473797)`)
		return err
	}); err != nil {
		t.Fatalf("建立目标行: %v", err)
	}
	return &Reader{
		HTTP:  httpclient.New(time.Second, 0),
		Store: store,
		Now:   func() time.Time { return time.Unix(1798473797, 0) },
	}
}

func target(url string) domain.Target {
	return domain.Target{Endpoint: url, Workspace: "ymall-test", Environment: "prod", DomainName: "aiops"}
}

// 在线读取：保存完整副本，两次同指纹刷新 read_at。
func TestReaderOnline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(fixtureBytes(t))
	}))
	defer srv.Close()
	r := newModelStore(t)
	m, cached, err := r.Read(context.Background(), "t1", target(srv.URL))
	if err != nil || cached {
		t.Fatalf("在线读取失败: cached=%v err=%v", cached, err)
	}
	testkit.Expect(t, len(m.EntitySets), 5)
	snap, err := r.Store.LatestModelSnapshot(context.Background(), "t1")
	if err != nil {
		t.Fatalf("读取副本: %v", err)
	}
	testkit.Expect(t, snap.ReadAt, int64(1798473797))
	if snap.Compatibility != m.Compatibility {
		t.Fatal("副本兼容指纹与解析结果不一致")
	}
}

// 离线副本降级：查询失败但有副本 → cached=true、原 read_at；无副本 → 503。
func TestReaderCachedFallback(t *testing.T) {
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failing.Close()
	r := newModelStore(t)

	// 无副本：503 语义（ErrModelUnavailable）。
	_, _, err := r.Read(context.Background(), "t1", target(failing.URL))
	if err == nil || !strings.Contains(err.Error(), "模型不可读且无本地副本") {
		t.Fatalf("无副本应返回 MODEL_UNAVAILABLE: %v", err)
	}

	// 先在线读一次建立副本。
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(fixtureBytes(t))
	}))
	defer ok.Close()
	m, cached, err := r.Read(context.Background(), "t1", target(ok.URL))
	if err != nil || cached {
		t.Fatalf("建立副本失败: %v", err)
	}

	// 查询接口不可用：返回 cached=true 与原 read_at。
	m2, cached, err := r.Read(context.Background(), "t1", target(failing.URL))
	if err != nil {
		t.Fatalf("副本降级失败: %v", err)
	}
	if !cached {
		t.Fatal("降级读取应标记 cached=true")
	}
	testkit.Expect(t, m2.Fingerprint, m.Fingerprint)
	testkit.Expect(t, m2.ReadAt, m.ReadAt)
}
