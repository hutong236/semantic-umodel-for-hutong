package umodel

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/httpclient"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/umodel/umodeltest"
)

func newWriter(m *umodeltest.Mock) *Writer {
	return &Writer{HTTP: httpclient.New(time.Second, 0), Now: func() time.Time { return time.Unix(1798473797, 0) }}
}

func target(url string) domain.Target {
	return domain.Target{Endpoint: url, Workspace: "ymall-test", Environment: "prod", DomainName: "aiops"}
}

// Check：映射引用全部在模型中时通过；引用缺失或不兼容报错。
func TestCheckReferences(t *testing.T) {
	m := umodeltest.New()
	defer m.Close()
	w := newWriter(m)
	use := domain.ModelUse{
		EntitySets: []string{"aiops.application", "aiops.resource"},
		Fields: map[string][]string{
			"aiops.application": {"cmdb_id", "app_code"},
			"aiops.resource":    {"hostname", "ip_address"},
		},
		Relations: []domain.RelationElem{
			{Name: "aiops.application_runs_on_resource", Src: "aiops.application", Type: "runs_on", Dst: "aiops.resource"},
			{Name: "aiops.resource_belongs_to_application", Src: "aiops.resource", Type: "belongs_to", Dst: "aiops.application"},
		},
	}
	if err := w.Check(context.Background(), target(m.URL()), use); err != nil {
		t.Fatalf("合法引用应通过核对: %v", err)
	}

	// 字段缺失：app_code 不在模型时（外部工具把模型改回去）必须报错。
	bad := domain.ModelUse{
		EntitySets: []string{"aiops.application"},
		Fields:     map[string][]string{"aiops.application": {"app_code", "protected_field"}},
	}
	err := w.Check(context.Background(), target(m.URL()), bad)
	if err == nil || !strings.Contains(err.Error(), "protected_field") {
		t.Fatalf("字段引用缺失应报错: %v", err)
	}

	// 端点组合不合法。
	badRel := domain.ModelUse{
		EntitySets: []string{"aiops.dataset"},
		Relations:  []domain.RelationElem{{Src: "aiops.dataset", Type: "runs_on", Dst: "aiops.resource"}},
	}
	if err := w.Check(context.Background(), target(m.URL()), badRel); err == nil {
		t.Fatal("不合法端点组合应报错")
	}
}

// Check：模型不可读时零写入语义（MODEL_UNAVAILABLE）。
func TestCheckModelOffline(t *testing.T) {
	m := umodeltest.New()
	defer m.Close()
	m.SetQueryFail(true)
	w := newWriter(m)
	err := w.Check(context.Background(), target(m.URL()), domain.ModelUse{EntitySets: []string{"aiops.resource"}})
	if err == nil || !strings.Contains(err.Error(), "模型不可读") {
		t.Fatalf("模型离线应报 MODEL_UNAVAILABLE: %v", err)
	}
}

func entityRecord(id, kind string) map[string]any {
	return map[string]any{
		"__domain__": "aiops", "__entity_type__": "aiops." + kind, "__entity_id__": id,
		"__category__": "entity", "__method__": "Update",
		"__first_observed_time__": int64(1798473797), "__last_observed_time__": int64(1798473797),
		"__keep_alive_seconds__": int64(86400), "id": id, "environment": "prod",
		"source": "cmdb", "observed_sources": []string{"cmdb"}, "display_name": kind + "-" + id[:4],
	}
}

// Submit：请求体带 partial_success=false 与幂等键；全部成功返回 confirmed。
func TestSubmitConfirmed(t *testing.T) {
	m := umodeltest.New()
	defer m.Close()
	w := newWriter(m)
	batch := domain.Batch{
		Kind: domain.BatchEntities, Seq: 1,
		Records: []map[string]any{
			entityRecord("00000000000000000000000000000aa1", "application"),
			entityRecord("00000000000000000000000000000aa2", "resource"),
		},
		IdempotencyKey: "ymall-test|run-1|entities|1|digest",
	}
	receipt, err := w.Submit(context.Background(), target(m.URL()), batch)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	testkit.Expect(t, receipt.State, domain.ReceiptConfirmed)
	testkit.Expect(t, receipt.Accepted, 2)
	testkit.Expect(t, m.EntityCount(), 2)

	// 请求体检查。
	reqs := m.Requests()
	testkit.Expect(t, len(reqs), 1)
	if !strings.Contains(reqs[0].Path, "/entitystore/ymall-test/entities:write") {
		t.Fatalf("写入路径错误: %s", reqs[0].Path)
	}
	if !strings.Contains(reqs[0].Body, `"partial_success":false`) || !strings.Contains(reqs[0].Body, "ymall-test|run-1") {
		t.Fatalf("请求体应带 partial_success=false 与幂等键: %s", reqs[0].Body)
	}
}

// Submit：Update 保留原 __first_observed_time__（umodel-model.md 8.4）。
func TestSubmitKeepsFirstObservedTime(t *testing.T) {
	m := umodeltest.New()
	defer m.Close()
	w := newWriter(m)
	id := "00000000000000000000000000000bb1"
	first := entityRecord(id, "application")
	if _, err := w.Submit(context.Background(), target(m.URL()), domain.Batch{
		Kind: domain.BatchEntities, Records: []map[string]any{first}, IdempotencyKey: "k1",
	}); err != nil {
		t.Fatalf("首次写入: %v", err)
	}
	second := entityRecord(id, "application")
	second["__first_observed_time__"] = int64(1798473857)
	second["display_name"] = "renamed"
	if _, err := w.Submit(context.Background(), target(m.URL()), domain.Batch{
		Kind: domain.BatchEntities, Records: []map[string]any{second}, IdempotencyKey: "k2",
	}); err != nil {
		t.Fatalf("第二次写入: %v", err)
	}
	stored, ok := m.Entity(id)
	if !ok {
		t.Fatal("记录应已存在")
	}
	// 模拟服务经 JSON 解码，数值统一为 float64。
	if first, ok := stored["__first_observed_time__"].(float64); !ok || int64(first) != 1798473797 {
		t.Fatalf("__first_observed_time__ 应保留原值: %v", stored["__first_observed_time__"])
	}
	testkit.Expect(t, stored["display_name"], "renamed") // 整体替换
}

// Submit：响应 failed=1 判为明确拒绝。
func TestSubmitRejected(t *testing.T) {
	m := umodeltest.New()
	defer m.Close()
	m.SetFailRecord("__entity_id__", "00000000000000000000000000000cc2")
	w := newWriter(m)
	receipt, err := w.Submit(context.Background(), target(m.URL()), domain.Batch{
		Kind: domain.BatchEntities, Records: []map[string]any{
			entityRecord("00000000000000000000000000000cc1", "application"),
			entityRecord("00000000000000000000000000000cc2", "resource"),
		}, IdempotencyKey: "k3",
	})
	if err != nil {
		t.Fatalf("明确拒绝也应返回回执: %v", err)
	}
	testkit.Expect(t, receipt.State, domain.ReceiptRejected)
	testkit.Expect(t, receipt.Failed, 1)
	testkit.Expect(t, receipt.Accepted, 1)
}

// Submit：非法 ID 被模拟 uModel 拒绝（32 位小写 hex 校验）。
func TestSubmitInvalidIDRejected(t *testing.T) {
	m := umodeltest.New()
	defer m.Close()
	w := newWriter(m)
	receipt, err := w.Submit(context.Background(), target(m.URL()), domain.Batch{
		Kind: domain.BatchEntities, Records: []map[string]any{
			entityRecord("NOT-A-VALID-ID", "application"),
		}, IdempotencyKey: "k4",
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	testkit.Expect(t, receipt.State, domain.ReceiptRejected)
}

// Submit：sending 后断连 → unknown，不自动重发。
func TestSubmitUnknownAfterDrop(t *testing.T) {
	m := umodeltest.New()
	defer m.Close()
	w := newWriter(m)
	m.SetDropAfterRead(true)
	receipt, err := w.Submit(context.Background(), target(m.URL()), domain.Batch{
		Kind: domain.BatchEntities, Records: []map[string]any{
			entityRecord("00000000000000000000000000000dd1", "application"),
		}, IdempotencyKey: "k5",
	})
	if err == nil {
		t.Fatal("断连应返回调用错误")
	}
	testkit.Expect(t, receipt.State, domain.ReceiptUnknown)
	if m.EntityCount() != 0 {
		// 断连发生在读取请求体之后、响应之前：结果未知，不能断言写入与否。
		t.Log("注意：断连后模拟服务可能已入库，结果未知")
	}
}
