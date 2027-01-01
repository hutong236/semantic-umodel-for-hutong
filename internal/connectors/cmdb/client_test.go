package cmdb

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/connectors/cmdb/cmdbtest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/httpclient"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

func collectRequest(m *cmdbtest.Mock) domain.CollectRequest {
	return domain.CollectRequest{
		Source: domain.SourceCMDB,
		Connection: domain.ConnectionConfig{
			URL:            m.URL(),
			Auth:           "login",
			TimeoutSeconds: 5,
			Retries:        1,
			Options: map[string]any{
				"login_path":      "/api/v1/auth/login",
				"token_path":      "data.token",
				"page_size":       40.0, // 59 台设备需要 2 页
				"page_size_param": "size",
				"max_pages":       10.0,
			},
		},
		Credentials: domain.Credentials{Username: "svc", Secret: "pw"},
		WindowEnd:   time.Unix(1798473797, 0),
	}
}

// C-01 场景 1：七份数据分页读取完整。
func TestCollectFixtureCounts(t *testing.T) {
	m := cmdbtest.New(t)
	client := New(httpclient.New(5*time.Second, 1))
	snap, err := client.Collect(context.Background(), collectRequest(m))
	if err != nil {
		t.Fatalf("采集失败: %v", err)
	}
	// 夹具规模（cmdb-engineering.md 第 2 节：59 设备/112 关系/62 模型/12 关系类型/2 通用字段/18 分类）。
	testkit.Expect(t, []int{
		snap.Count("devices"), snap.Count("relations"), snap.Count("device_models"),
		snap.Count("relation_types"), snap.Count("common_fields"), snap.Count("category_tree"),
	}, []int{59, 112, 62, 12, 2, 18})
	testkit.Expect(t, snap.ObservedAt, int64(1798473797))

	// 字段目录合并设备模型字段与通用字段（192 个字段名，80 个在设备上有值）。
	modelFields := map[string]bool{}
	for _, rec := range snap.Records["device_models"] {
		fields, _ := rec["fields"].([]any)
		for _, f := range fields {
			if fm, ok := f.(map[string]any); ok {
				modelFields[fm["name"].(string)] = true
			}
		}
	}
	common := map[string]bool{}
	for _, rec := range snap.Records["common_fields"] {
		common[rec["name"].(string)] = true
	}
	catalog := map[string]domain.CatalogField{}
	for _, f := range snap.Catalog {
		catalog[f.Name] = f
	}
	for name := range modelFields {
		if _, ok := catalog[name]; !ok {
			t.Fatalf("字段目录缺少模型字段 %s", name)
		}
	}
	for name := range common {
		if _, ok := catalog[name]; !ok {
			t.Fatalf("字段目录缺少通用字段 %s", name)
		}
	}
	if len(catalog) != 192 {
		t.Fatalf("字段目录应为 192 个字段名（模型字段+通用字段，去重），实际 %d", len(catalog))
	}
	if f := catalog["app_code"]; f.Label == "" || len(f.InModels) == 0 {
		t.Fatalf("字段目录条目缺少显示名称与模型归属: %+v", f)
	}
	if f := catalog["hostname"]; f.WithValues <= 0 {
		t.Fatalf("hostname 应统计有值设备数: %+v", f)
	}
}

// C-01 场景 4 + Gate A：采集零远端副作用、固定顺序、不传 project_id。
func TestCollectRequestOrderAndNoSideEffects(t *testing.T) {
	m := cmdbtest.New(t)
	client := New(httpclient.New(5*time.Second, 1))
	if _, err := client.Collect(context.Background(), collectRequest(m)); err != nil {
		t.Fatalf("采集失败: %v", err)
	}
	want := []string{
		"POST /api/v1/auth/login",
		"GET /api/v1/device-models",
		"GET /api/v1/common-fields",
		"GET /api/v1/model-categories/tree",
		"GET /api/v1/relation-types",
		// 设备 59 台、每页 40 条 → 2 页；关系 112 条 → 3 页。
		"GET /api/v1/devices",
		"GET /api/v1/devices",
		"GET /api/v1/device-relations",
		"GET /api/v1/device-relations",
		"GET /api/v1/device-relations",
	}
	reqs := m.Requests()
	got := make([]string, 0, len(reqs))
	for _, r := range reqs {
		got = append(got, r.Method+" "+r.Path)
	}
	testkit.Expect(t, got, want)
	for _, r := range m.Requests() {
		if r.Method == "GET" && strings.Contains(r.Query, "project_id") {
			t.Fatalf("采集不得传 project_id: %s?%s", r.Path, r.Query)
		}
		if r.Method != "GET" && r.Path != "/api/v1/auth/login" {
			t.Fatalf("采集只允许 GET 与登录 POST: %s %s", r.Method, r.Path)
		}
	}
}

// C-01 场景 2：分页保护生效——重复页报错终止。
func TestCollectDuplicatePageFails(t *testing.T) {
	m := cmdbtest.New(t)
	m.SetDuplicatePage(true)
	client := New(httpclient.New(5*time.Second, 1))
	_, err := client.Collect(context.Background(), collectRequest(m))
	if err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("重复页应报错终止: %v", err)
	}
}

// C-01 场景 2：分页保护生效——超过 max_pages 报错终止。
func TestCollectMaxPagesFails(t *testing.T) {
	m := cmdbtest.New(t)
	req := collectRequest(m)
	req.Connection.Options["max_pages"] = 1.0 // 59 台设备、每页 40 条需要 2 页
	client := New(httpclient.New(5*time.Second, 1))
	_, err := client.Collect(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "max_pages") {
		t.Fatalf("超过 max_pages 应报错终止: %v", err)
	}
}

// C-01 场景 3：token 失效重登一次。
func TestCollectReloginOnce(t *testing.T) {
	m := cmdbtest.New(t)
	m.SetDevices401Once(true)
	client := New(httpclient.New(5*time.Second, 1))
	snap, err := client.Collect(context.Background(), collectRequest(m))
	if err != nil {
		t.Fatalf("401 后重登应继续采集: %v", err)
	}
	testkit.Expect(t, snap.Count("devices"), 59)

	// 再次 401 报错终止：设备请求恒 401（重登后仍失败）。
	m.SetDevices401Always(true)
	if _, err := client.Collect(context.Background(), collectRequest(m)); err == nil {
		t.Fatal("重登后再次 401 应报错终止")
	}
}

// 无凭据（auth=none）采集：不登录。
func TestCollectNoAuth(t *testing.T) {
	m := cmdbtest.New(t)
	req := collectRequest(m)
	req.Connection.Auth = "none"
	client := New(httpclient.New(5*time.Second, 1))
	snap, err := client.Collect(context.Background(), req)
	if err != nil {
		t.Fatalf("auth=none 采集失败: %v", err)
	}
	testkit.Expect(t, snap.Count("devices"), 59)
	reqs := m.Requests()
	if len(reqs) > 0 && reqs[0].Path == "/api/v1/auth/login" {
		t.Fatal("auth=none 不应登录")
	}
}
