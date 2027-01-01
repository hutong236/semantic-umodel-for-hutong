package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/auth"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/connectors/cmdb"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/connectors/cmdb/cmdbtest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/httpclient"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/secret"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage/storagetest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/umodel"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/umodel/umodeltest"
)

// now 固定采集时钟（testdata/snapshot/manifest.json 的 collected_at）。
var testNow = time.Unix(1798473797, 0)

// env 组装完整任务运行器环境：已迁移存储、两个模拟服务、默认配置与凭据。
type env struct {
	t        *testing.T
	store    *storage.Store
	secrets  *secret.Manager
	cmdb     *cmdbtest.Mock
	umodel   *umodeltest.Mock
	runner   *Runner
	targetID string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	store := storagetest.MustOpen(t, "jobs.db")
	dir := t.TempDir()
	secrets, err := secret.Load(ctx, dir, "", false)
	if err != nil {
		t.Fatalf("加载密钥: %v", err)
	}
	e := &env{t: t, store: store, secrets: secrets, targetID: "t1"}
	e.cmdb = cmdbtest.New(t)
	e.umodel = umodeltest.New()
	t.Cleanup(e.umodel.Close)

	// 目标：活动状态，workspace=ymall-test（夹具身份参数）。
	if err := store.Tx(ctx, func(tx *sql.Tx) error {
		if err := store.CreateTargetTx(tx, storage.Target{
			ID: "t1", Endpoint: e.umodel.URL(), Workspace: "ymall-test",
			Environment: "prod", Domain: "aiops",
			Revision: 1, ExecutionRevision: 1, CreatedAt: testNow.Unix(),
		}, mustJSON(map[string]any{
			"domain": "aiops", "formal": false, "batch_size": 100,
			"history_retention_days": 90, "enabled_sources": []string{"cmdb"},
			"umodel_auth": "none", "umodel_timeout_seconds": 5, "umodel_retries": 0,
		}), []byte(`{"enabled":false,"sync_interval_seconds":300,"sync_retry_count":0,"sync_retry_delay_seconds":60}`), "", testNow.Unix()); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE targets SET active=1 WHERE id='t1'`)
		return err
	}); err != nil {
		t.Fatalf("建立目标: %v", err)
	}

	// 连接配置（指向模拟 CMDB）与凭据（owner=cmdb，密文落库）。
	e.putConfig("connection", "cmdb", "", map[string]any{
		"url": e.cmdb.URL(), "auth": "login", "timeout_seconds": 5, "retries": 0,
		"options": map[string]any{
			"login_path": "/api/v1/auth/login", "token_path": "data.token",
			"page_size": 40, "max_pages": 10,
		},
	}, 1)
	if err := store.Tx(ctx, func(tx *sql.Tx) error {
		aad := "t1\x00cmdb"
		nonce, ciphertext, err := secrets.Encrypt(aad, []byte(`{"username":"svc","secret":"pw"}`))
		if err != nil {
			return err
		}
		_, err = store.PutCredentialTx(tx, "t1", "cmdb", secrets.KeyID(), nonce, ciphertext, testNow.Unix())
		return err
	}); err != nil {
		t.Fatalf("写入凭据: %v", err)
	}

	// 运行者外键：建立 actor 账号（jobs 测试只用 ID，不登录）。
	hasher := auth.NewPasswordHasher()
	for _, u := range []struct{ id, login string }{
		{"u-admin", "admin"}, {"u-designer", "designer"}, {"u-operator", "operator"},
	} {
		if err := store.CreateUser(ctx, storage.User{
			ID: u.id, Login: u.login, Role: "admin", Enabled: true, Version: 1,
			CreatedAt: testNow.Unix(), UpdatedAt: testNow.Unix(),
		}, hasher.Hash("test-pw")); err != nil {
			t.Fatalf("建立账号 %s: %v", u.login, err)
		}
	}

	// 默认 selection；mapping/composition 在预读模型后按兼容指纹落库。
	e.putConfig("selection", "cmdb", "", map[string]any{"include_device_ids": []int{54, 59, 60, 55, 56, 57, 58}}, 1)

	// 预读模型建立副本（T1 冻结需要兼容指纹）。
	reader := e.newReader()
	if _, _, err := reader.Read(ctx, "t1", e.modelTarget()); err != nil {
		t.Fatalf("预读模型: %v", err)
	}
	e.putMappingAndComposition()

	e.runner = &Runner{
		Store:   store,
		Secrets: secrets,
		Connectors: map[string]domain.Connector{
			"cmdb": cmdb.New(httpclient.New(5*time.Second, 0)),
		},
		Reader: reader,
		Writer: &umodel.Writer{HTTP: httpclient.New(5*time.Second, 0), Now: func() time.Time { return testNow }},
		Now:    func() time.Time { return testNow },
	}
	// 任务在 T1 提交后异步执行：测试结束前停掉执行器，保证无残留 goroutine
	// 访问存储与模拟服务（cleanup 后进先出：先停执行器再关模拟服务）。
	t.Cleanup(e.runner.Shutdown)
	return e
}

func (e *env) newReader() *model.Reader {
	return &model.Reader{
		HTTP:  httpclient.New(5*time.Second, 0),
		Store: e.store,
		Now:   func() time.Time { return testNow },
	}
}

func (e *env) modelTarget() domain.Target {
	// 每次取最新地址（mock 重启后 URL 变化）。
	return domain.Target{Endpoint: e.umodel.URL(), Workspace: "ymall-test", Environment: "prod", DomainName: "aiops"}
}

func (e *env) putConfig(component, source, compatibility string, body any, revision int) {
	e.t.Helper()
	if err := e.store.Tx(context.Background(), func(tx *sql.Tx) error {
		return e.store.AppendConfigTx(tx, e.targetID, revision, component, source, compatibility,
			mustJSON(body), "", testNow.Unix())
	}); err != nil {
		e.t.Fatalf("写入配置 %s: %v", component, err)
	}
}

// putMappingAndComposition 以 aiops 默认映射与合成规则落库（compatibility 取预读模型的兼容指纹）。
func (e *env) putMappingAndComposition() {
	e.t.Helper()
	snap, err := e.store.LatestModelSnapshot(context.Background(), e.targetID)
	if err != nil {
		e.t.Fatalf("读取模型副本: %v", err)
	}
	e.putConfig("mapping", "cmdb", snap.Compatibility, defaultMappingBody(), 1)
	e.putConfig("composition", "", snap.Compatibility, defaultCompositionBody(), 1)
}

func defaultMappingBody() map[string]any {
	return map[string]any{
		"entities": []map[string]any{
			{"record": "22", "entityType": "application"},
			{"record": "*", "entityType": "resource"},
		},
		"keys": map[string]any{
			"application": map[string]any{"mode": "template", "template": "cmdb:{id}"},
			"resource":    map[string]any{"mode": "template", "template": "cmdb:{id}"},
			"service":     map[string]any{"mode": "paths", "paths": []string{"field_values.service_name"}, "normalize": true},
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
			{"from": "contains", "type": "contains", "attrs": map[string]any{"evidence_url": map[string]any{"mode": "template", "template": "{url}/devices/{source_device_id}"}}},
			{"from": "runs_on", "type": "runs_on", "attrs": map[string]any{"evidence_url": map[string]any{"mode": "template", "template": "{url}/devices/{source_device_id}"}}},
			{"from": "depends_on", "type": "depends_on", "attrs": map[string]any{"evidence_url": map[string]any{"mode": "template", "template": "{url}/devices/{source_device_id}"}}},
			{"from": "belongs_to", "type": "belongs_to", "attrs": map[string]any{"evidence_url": map[string]any{"mode": "template", "template": "{url}/devices/{source_device_id}"}}},
		},
	}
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

func mustJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

// graphOutput 解析 run_outputs 的 graph 与 issues 产物。
func (e *env) graphOutput(runID string) (entities, relations []map[string]any, issues []domain.Issue) {
	e.t.Helper()
	_, codec, content, err := e.store.RunOutput(context.Background(), e.targetID, runID, "graph")
	if err != nil {
		e.t.Fatalf("读取 graph 产物: %v", err)
	}
	if codec != "gzip" {
		e.t.Fatalf("graph 产物 codec 应为 gzip: %s", codec)
	}
	var graph struct {
		Entities  []map[string]any `json:"entities"`
		Relations []map[string]any `json:"relations"`
	}
	if err := decodeGzip(content, &graph); err != nil {
		e.t.Fatalf("解压 graph: %v", err)
	}
	_, _, issueContent, err := e.store.RunOutput(context.Background(), e.targetID, runID, "issues")
	if err == nil {
		_ = decodeGzip(issueContent, &issues)
	}
	return graph.Entities, graph.Relations, issues
}

// remoteWrites 统计模拟 uModel 收到的写请求（entities:write / relations:write / elements）。
func (e *env) remoteWrites() int {
	n := 0
	for _, req := range e.umodel.Requests() {
		if strings.HasSuffix(req.Path, "entities:write") ||
			strings.HasSuffix(req.Path, "relations:write") ||
			strings.HasSuffix(req.Path, "/elements") {
			n++
		}
	}
	return n
}
