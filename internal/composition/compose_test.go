package composition

import (
	"encoding/json"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/config"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/mapping"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model/modeltest"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// fixtureSnapshot 与 mapping 包同构的 CMDB 快照构造（设备 fv 展开为 field_values）。
func fixtureSnapshot(t *testing.T) domain.RawSnapshot {
	fixture := testkit.Load(t, "snapshot/cmdb.json")
	var raw struct {
		Models        []map[string]any `json:"models"`
		CommonFields  []map[string]any `json:"commonFields"`
		RelationTypes []map[string]any `json:"relationTypes"`
		Devices       []map[string]any `json:"devices"`
		Relations     [][]any          `json:"relations"`
	}
	if err := fixture.JSON(&raw); err != nil {
		t.Fatalf("解析 CMDB 夹具: %v", err)
	}
	devices := make([]map[string]any, 0, len(raw.Devices))
	for _, d := range raw.Devices {
		rec := make(map[string]any, len(d)+1)
		for k, v := range d {
			if k == "fv" {
				rec["field_values"] = v
				continue
			}
			rec[k] = v
		}
		if _, ok := rec["field_values"]; !ok {
			rec["field_values"] = map[string]any{}
		}
		devices = append(devices, rec)
	}
	relations := make([]map[string]any, 0, len(raw.Relations))
	for _, row := range raw.Relations {
		relations = append(relations, map[string]any{
			"id": row[0], "relation_type": row[1],
			"source_device_id": row[2], "target_device_id": row[3], "status": row[4],
		})
	}
	return domain.RawSnapshot{
		Source:     domain.SourceCMDB,
		ObservedAt: fixture.Manifest.CollectedAt,
		Records: map[string][]map[string]any{
			"device_models":  raw.Models,
			"common_fields":  raw.CommonFields,
			"relation_types": raw.RelationTypes,
			"devices":        devices, "relations": relations,
		},
		BaseURL: "http://cmdb.observe.io",
	}
}

// convertFixture 执行默认映射转换，返回 Compose 的输入。
func convertFixture(t *testing.T) ([]domain.Candidate, []domain.Edge) {
	t.Helper()
	rules := config.DefaultCMDBMapping()
	rules.Selection = domain.Selection{IncludeDeviceIDs: config.DefaultCMDBSelection()}
	candidates, edges, issues := mapping.Convert(fixtureSnapshot(t), rules, modeltest.AiopsModel(t))
	for _, i := range issues {
		if i.Blocking() {
			t.Fatalf("转换不应有阻断错误: %+v", i)
		}
	}
	return candidates, edges
}

func composeComp() domain.Composition {
	return config.DefaultComposition("ymall-test", "prod", "aiops", 1798473797)
}

// C-01 合成首断言：7 实体、7 关系，source=cmdb、observed_sources=["cmdb"]。
func TestComposeCMDBCounts(t *testing.T) {
	candidates, edges := convertFixture(t)
	graph, issues := Compose(candidates, edges, composeComp(), modeltest.AiopsModel(t))
	for _, i := range issues {
		if i.Blocking() {
			t.Fatalf("合成不应有阻断错误: %+v", i)
		}
	}
	testkit.Expect(t, []int{len(graph.Entities), len(graph.Relations)}, []int{7, 7})
	for _, e := range graph.Entities {
		testkit.Expect(t, e["source"], "cmdb")
		testkit.Expect(t, e["observed_sources"], []string{"cmdb"})
	}
	for _, r := range graph.Relations {
		testkit.Expect(t, r["source"], "cmdb")
	}
}

// 实体 ID 与 testdata/aiops/graph.json 一致（同键同类型同工作空间算出同 ID）。
func TestComposeEntityIDsMatchGraphFixture(t *testing.T) {
	fixture := testkit.Load(t, "aiops/graph.json")
	var want struct {
		Entities []map[string]any `json:"entities"`
	}
	if err := fixture.JSON(&want); err != nil {
		t.Fatalf("解析图夹具: %v", err)
	}
	wantIDs := map[string]string{}
	for _, e := range want.Entities {
		id, _ := e["__entity_id__"].(string)
		typ, _ := e["__entity_type__"].(string)
		cmdbID, _ := e["cmdb_id"].(string)
		if typ == "aiops.application" || typ == "aiops.resource" {
			wantIDs[typ+"|"+cmdbID] = id
		}
	}
	candidates, edges := convertFixture(t)
	graph, _ := Compose(candidates, edges, composeComp(), modeltest.AiopsModel(t))
	for _, e := range graph.Entities {
		typ, _ := e["__entity_type__"].(string)
		cmdbID, _ := e["cmdb_id"].(string)
		id, _ := e["__entity_id__"].(string)
		wantID, ok := wantIDs[typ+"|"+cmdbID]
		if !ok {
			continue
		}
		testkit.Expect(t, id, wantID)
		if e["id"] != id {
			t.Fatalf("实体字段 id 应等于 __entity_id__: %v", e)
		}
		if e["environment"] != "prod" || e["__domain__"] != "aiops" {
			t.Fatalf("协议字段错误: %v", e)
		}
	}
}

// evidence_url 按 {url}/devices/{source_device_id} 生成，与转换夹具一致。
func TestComposeEvidenceURL(t *testing.T) {
	candidates, edges := convertFixture(t)
	graph, _ := Compose(candidates, edges, composeComp(), modeltest.AiopsModel(t))
	found := map[string]string{}
	for _, r := range graph.Relations {
		src, _ := r["__src_entity_id__"].(string)
		typ, _ := r["__relation_type__"].(string)
		dst, _ := r["__dest_entity_id__"].(string)
		found[typ+"|"+src+"|"+dst], _ = r["evidence_url"].(string)
	}
	if len(found) != 7 {
		t.Fatalf("应有 7 条关系: %v", found)
	}
	for _, v := range found {
		if v == "" || !stringContains(v, "http://cmdb.observe.io/devices/") {
			t.Fatalf("evidence_url 应指向 CMDB 设备详情页: %q", v)
		}
	}
}

// 无基线差异：has_baseline=false，不产生消失误报。
func TestDiffNoBaseline(t *testing.T) {
	candidates, edges := convertFixture(t)
	graph, _ := Compose(candidates, edges, composeComp(), modeltest.AiopsModel(t))
	res := Diff(graph, nil)
	testkit.Expect(t, res.HasBaseline, false)
	testkit.Expect(t, len(res.Added), 0)
	testkit.Expect(t, len(res.Removed), 0)
	testkit.Expect(t, len(res.Changed), 0)
}

// 差异忽略观测时间：仅首末观测时间不同的记录不计为变化。
func TestDiffIgnoresObservedTime(t *testing.T) {
	candidates, edges := convertFixture(t)
	graph, _ := Compose(candidates, edges, composeComp(), modeltest.AiopsModel(t))
	// 构造仅观测时间不同的基线：所有时间字段后移 60 秒。
	baseline := cloneGraph(graph)
	for _, e := range baseline.Entities {
		e["__first_observed_time__"] = e["__first_observed_time__"].(int64) + 60
		e["__last_observed_time__"] = e["__last_observed_time__"].(int64) + 60
	}
	for _, r := range baseline.Relations {
		r["__first_observed_time__"] = r["__first_observed_time__"].(int64) + 60
		r["__last_observed_time__"] = r["__last_observed_time__"].(int64) + 60
	}
	res := Diff(graph, &baseline)
	testkit.Expect(t, []int{len(res.Changed), len(res.Added), len(res.Removed)}, []int{0, 0, 0})

	// 字段值变化必须计入。
	changedBaseline := cloneGraph(graph)
	for _, e := range changedBaseline.Entities {
		if v, ok := e["version"].(string); ok && v != "" {
			e["version"] = v + "-old"
			break
		}
	}
	res2 := Diff(graph, &changedBaseline)
	testkit.Expect(t, len(res2.Changed), 1)
}

// decodeRows 把图行做 JSON 编解码往返，模拟 gzip 基线的解码退化
// （int64→float64、[]string→[]any），与 stored 基线行的真实类型口径一致
// （trial.go diffAgainstRun 用 DecodeGzipJSON 解码基线产物）。
func decodeRows(t *testing.T, rows []map[string]any) []map[string]any {
	t.Helper()
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatalf("序列化图行: %v", err)
	}
	var out []map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("解码图行: %v", err)
	}
	return out
}

// TestDiffDecodedBaselineTypeCoherence 是返工 D2 的端到端类型口径回归：
// Tester 黑盒实测 trial 与基线产物逐字段相等（仅观测时间不同）时，stored diff
// 的基线分支却全量误报 changed——根因是内存图（int64/[]string）与 gzip JSON
// 解码基线（float64/[]any）按具体类型分支比较，同值异型判不等。本用例构造
// 真实管线两侧的类型口径：仅观测时间不同时 changed 必须为 0。
func TestDiffDecodedBaselineTypeCoherence(t *testing.T) {
	candidates, edges := convertFixture(t)
	graph, _ := Compose(candidates, edges, composeComp(), modeltest.AiopsModel(t))
	// 基线 = 同一图经 JSON 解码退化 + 仅观测时间后移 60 秒（解码态 float64）。
	baseline := domain.Graph{
		Entities:  decodeRows(t, graph.Entities),
		Relations: decodeRows(t, graph.Relations),
	}
	for _, e := range baseline.Entities {
		e["__first_observed_time__"] = e["__first_observed_time__"].(float64) + 60
		e["__last_observed_time__"] = e["__last_observed_time__"].(float64) + 60
	}
	for _, r := range baseline.Relations {
		r["__first_observed_time__"] = r["__first_observed_time__"].(float64) + 60
		r["__last_observed_time__"] = r["__last_observed_time__"].(float64) + 60
	}
	res := Diff(graph, &baseline)
	testkit.Expect(t, []int{len(res.Changed), len(res.Added), len(res.Removed)}, []int{0, 0, 0})

	// 解码退化基线上的真实字段变化仍必须计入（观测时间忽略不扩大为全忽略）。
	drifted := domain.Graph{
		Entities:  decodeRows(t, graph.Entities),
		Relations: decodeRows(t, graph.Relations),
	}
	driftedOne := false
	for _, e := range drifted.Entities {
		if v, ok := e["version"].(string); ok && v != "" {
			e["version"] = v + "-old"
			driftedOne = true
			break
		}
	}
	if !driftedOne {
		t.Fatal("夹具应存在带 version 的实体")
	}
	res2 := Diff(graph, &drifted)
	testkit.Expect(t, len(res2.Changed), 1)
}

func cloneGraph(g domain.Graph) domain.Graph {
	out := domain.Graph{Entities: []map[string]any{}, Relations: []map[string]any{}}
	for _, e := range g.Entities {
		out.Entities = append(out.Entities, cloneMap(e))
	}
	for _, r := range g.Relations {
		out.Relations = append(out.Relations, cloneMap(r))
	}
	return out
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func stringContains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
