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
	raw, err := os.ReadFile(filepath.Join("testdata", "aiops-query.json"))
	if err != nil {
		t.Fatalf("读取 aiops 模型夹具: %v", err)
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
